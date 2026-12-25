package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/verovec/truth-in-stream/backend/internal/claimtype"
	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/source"
)

var debateDay = time.Date(2022, 4, 20, 0, 0, 0, 0, time.UTC)

func datedEvidence(id, publicationDate string) source.Evidence {
	evidence := ev(source.KindWebSearch, id, id)
	evidence.Source.Date = publicationDate
	return evidence
}

func TestRouterKeepsOnlyEvidencePublishedBeforeTheDebate(t *testing.T) {
	t.Parallel()
	evidence := []source.Evidence{
		datedEvidence("before", "2022-04-19"),
		datedEvidence("after", "2023-01-01"),
	}
	tests := []struct {
		name       string
		debateDate time.Time
		wantIDs    []string
	}{
		{name: "mode off keeps everything", wantIDs: []string{"before", "after"}},
		{name: "mode on", debateDate: debateDay, wantIDs: []string{"before"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// The preferred adapter is thin once filtered, so the web fallback runs
			// too and both branches go through the filter.
			press := &fakeRetriever{kind: source.KindAttribution, evidence: evidence}
			web := &fakeRetriever{kind: source.KindWebSearch, evidence: evidence}
			router := newRouterT(t, []source.Retriever{press, web}, RouterConfig{MinResults: 5})

			kept, err := router.Retrieve(domain.WithDebateDate(t.Context(), tc.debateDate), "une citation", claimtype.Attribution, nil)
			if err != nil {
				t.Fatalf("Retrieve: %v", err)
			}
			var keptIDs []string
			for _, e := range kept {
				keptIDs = append(keptIDs, e.ID.SourceID)
			}
			if diff := cmp.Diff(tc.wantIDs, keptIDs); diff != "" {
				t.Errorf("kept evidence mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// debateDateSpy is a political verifier that records what reached it.
type debateDateSpy struct {
	debateDate time.Time
	passages   []string
}

func (s *debateDateSpy) VerifyPolitical(ctx context.Context, _ string, passages []EvidencePassage) (PoliticalVerdict, error) {
	s.debateDate = domain.DebateDateFrom(ctx)
	for _, p := range passages {
		s.passages = append(s.passages, p.Text)
	}
	return PoliticalVerdict{Literal: LiteralUnverifiable, Basis: BasisKnowledge}, nil
}

// TestDebateDateReachesTheVerifier runs the whole live pipeline, so a context
// dropped anywhere between the session and the verdict fails here.
func TestDebateDateReachesTheVerifier(t *testing.T) {
	t.Parallel()
	statement := "le chômage a baissé de 2 points."
	stream := &fakeSegmentStream{transcripts: finalize(domain.Segment{
		Start: time.Second, End: 2 * time.Second, Text: statement, Speaker: "A",
	})}
	web := &fakeRetriever{kind: source.KindWebSearch, evidence: []source.Evidence{
		datedEvidence("before", "2022-04-19"),
		datedEvidence("after", "2023-01-01"),
	}}
	verifier := &debateDateSpy{}
	analyzer := politicalFixture(t, stream, liveMatcher{}, VerifyPathConfig{
		Decomposer: fakeDecomposer{byText: map[string][]string{statement: {statement}}},
		Verifier:   &fakeVerifier{},
	}, PoliticalConfig{
		Classifier: fakeClassifier{byClaim: map[string]claimtype.Type{statement: claimtype.Causal}},
		Retriever:  newRouterT(t, []source.Retriever{web}, RouterConfig{MinResults: 1}),
		Verifier:   verifier,
	})

	events, err := analyzer.Run(domain.WithDebateDate(t.Context(), debateDay), nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	drainLiveEvents(t, events)

	if !verifier.debateDate.Equal(debateDay) {
		t.Errorf("verifier saw debate date %v, want %v", verifier.debateDate, debateDay)
	}
	if diff := cmp.Diff([]string{"before"}, verifier.passages); diff != "" {
		t.Errorf("passages mismatch (-want +got):\n%s", diff)
	}
}

func TestSemanticCacheKeepsDebateDatesApart(t *testing.T) {
	t.Parallel()
	path := &VerifyPath{cache: newSemanticCache(time.Minute, 0.9, 16)}
	embedding := []float32{0.6, 0.8}
	claim := "le chômage a augmenté"
	asOfDebate := domain.WithDebateDate(t.Context(), debateDay)

	path.cachePut(t.Context(), embedding, claim, SourceVerified, &VerifiedVerdict{Verdict: VerdictCredible})
	if _, found := path.cacheGet(asOfDebate, embedding, claim); found {
		t.Error("a verdict made with today's knowledge was replayed as of the debate date")
	}

	path.cachePut(asOfDebate, embedding, claim, SourceVerified, &VerifiedVerdict{Verdict: VerdictUnverifiable})
	if entry, found := path.cacheGet(t.Context(), embedding, claim); !found || entry.verdict.Verdict != VerdictCredible {
		t.Errorf("without a debate date: entry = %+v (found %t), want the verdict made without one", entry, found)
	}
	if entry, found := path.cacheGet(asOfDebate, embedding, claim); !found || entry.verdict.Verdict != VerdictUnverifiable {
		t.Errorf("with a debate date: entry = %+v (found %t), want the verdict made with it", entry, found)
	}
}

func TestMatcherSkipsCuratedClaimsWithADebateDate(t *testing.T) {
	t.Parallel()
	curated := &fakeSearcher{hits: []domain.ClaimMatch{{ID: "c1", Text: "Le chômage recule.", Verdict: domain.VerdictCorroborates}}}
	matcher, err := NewMatcher(&fakeEmbedder{vecs: [][]float32{queryVec()}}, curated, &fakeEvidence{}, MatcherConfig{
		TopK: 1, ScoreThreshold: 0.5, MaxResults: 1, EmbedConcurrency: 1, Timeout: time.Minute,
		ConfidenceClusterSize: 1, ConfidenceLeadWeight: 1, ConfidenceBodyWeight: 1,
	})
	if err != nil {
		t.Fatalf("NewMatcher: %v", err)
	}
	tests := []struct {
		name        string
		ctx         context.Context
		wantMatches int
	}{
		{name: "without a debate date", ctx: t.Context(), wantMatches: 1},
		{name: "with a debate date", ctx: domain.WithDebateDate(t.Context(), debateDay), wantMatches: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			matches, err := matcher.claimMatches(tc.ctx, "Le chômage recule.", queryVec())
			if err != nil {
				t.Fatalf("claimMatches: %v", err)
			}
			if len(matches) != tc.wantMatches {
				t.Errorf("%d matches, want %d", len(matches), tc.wantMatches)
			}
		})
	}
}

// TestStoredAnalysisIsReplayedOnlyForItsOwnDebateDate covers a video whose date
// was changed after its analysis, then re-run without success: the old verdicts
// must not be replayed as if they were judged as of the new date.
func TestStoredAnalysisIsReplayedOnlyForItsOwnDebateDate(t *testing.T) {
	t.Parallel()
	stored := validStored(t, storedEvents())
	stored.Engine = []byte(`{"debate_date":"2022-04-20"}`)
	reader, err := NewStoredAnalysisReader(fakeSpeakerVideos{}, &fakeAnalysisStore{stored: stored}, discardLogger())
	if err != nil {
		t.Fatalf("NewStoredAnalysisReader: %v", err)
	}
	tests := []struct {
		name       string
		debateDate time.Time
		wantFound  bool
	}{
		{name: "same date", debateDate: debateDay, wantFound: true},
		{name: "another date", debateDate: debateDay.AddDate(0, 0, 1)},
		{name: "no date"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, found, err := reader.Snapshot(domain.WithDebateDate(t.Context(), tc.debateDate), "v1")
			if err != nil || found != tc.wantFound {
				t.Errorf("found = %v, err = %v, want found = %v", found, err, tc.wantFound)
			}
		})
	}
}

// memoryCache is an AnalysisCache that keeps its payloads by key.
type memoryCache map[string][]byte

func (c memoryCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	payload, found := c[key]
	return payload, found, nil
}

func (c memoryCache) Put(_ context.Context, key string, payload []byte, _ time.Duration) error {
	c[key] = payload
	return nil
}

func TestSnapshotIsReplayedOnlyForItsOwnDebateDate(t *testing.T) {
	t.Parallel()
	dates := map[string]time.Time{
		"no date":       {},
		"debate day":    debateDay,
		"the day after": debateDay.AddDate(0, 0, 1),
	}
	for storedName, storedDate := range dates {
		t.Run("stored with "+storedName, func(t *testing.T) {
			t.Parallel()
			cache := memoryCache{}
			persister, err := NewSnapshotPersister(cache, time.Hour, discardLogger())
			if err != nil {
				t.Fatal(err)
			}
			reader, err := NewSnapshotReader(cache, discardLogger())
			if err != nil {
				t.Fatal(err)
			}
			if err := persister.Persist(domain.WithDebateDate(t.Context(), storedDate), "v1", storedEvents()); err != nil {
				t.Fatal(err)
			}
			for readName, readDate := range dates {
				_, found, err := reader.Snapshot(domain.WithDebateDate(t.Context(), readDate), "v1")
				if err != nil {
					t.Fatal(err)
				}
				if want := readName == storedName; found != want {
					t.Errorf("read with %s: found = %t, want %t", readName, found, want)
				}
			}
		})
	}
}

// debateDateRunner records the debate date the analysis ran with.
type debateDateRunner struct {
	fakeLiveRunner
	debateDate time.Time
}

func (r *debateDateRunner) Run(ctx context.Context, audio <-chan []byte) (<-chan LiveEvent, error) {
	r.debateDate = domain.DebateDateFrom(ctx)
	return r.fakeLiveRunner.Run(ctx, audio)
}

func TestVideoAnalyzerRunsAndStampsTheDebateDate(t *testing.T) {
	t.Parallel()
	fx := newVideoAnalyzerFixture(t, VideoAnalyzerConfig{Engine: EngineMetadata{TranscriberModel: "u3-rt-pro"}})
	runner := &debateDateRunner{fakeLiveRunner: fakeLiveRunner{final: storedEvents()}}
	fx.analyzer.analyzer = runner
	fx.store.video = domain.Video{ID: "v1", DebateDate: debateDay}
	fx.streamer.streams = []*fakeAudioStream{{frames: closedFrames(pcmFrames(1)...)}}

	if err := fx.analyzer.Start(t.Context(), "v1"); err != nil {
		t.Fatalf("Start: %v", err)
	}

	if !runner.debateDate.Equal(debateDay) {
		t.Errorf("the pipeline ran with debate date %v, want %v", runner.debateDate, debateDay)
	}
	_, _, _, engineJSON := fx.persister.snapshot()
	var engine EngineMetadata
	if err := json.Unmarshal(engineJSON, &engine); err != nil {
		t.Fatalf("unmarshal engine: %v", err)
	}
	if engine.DebateDate != "2022-04-20" || engine.TranscriberModel != "u3-rt-pro" {
		t.Errorf("engine = %+v, want the configured metadata plus the debate date", engine)
	}
}

func TestProvablyBefore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		publicationDate string
		want            bool
	}{
		{name: "day before", publicationDate: "2022-04-19", want: true},
		{name: "timestamp of the day before", publicationDate: "2022-04-19T23:59:00", want: true},
		{name: "debate day", publicationDate: "2022-04-20", want: false},
		{name: "after the debate", publicationDate: "2023-01-01", want: false},
		{name: "undated", publicationDate: "", want: false},
		{name: "relative age", publicationDate: "3 days ago", want: false},
		{name: "coarse period", publicationDate: "2021-Q4", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := provablyBefore(debateDay, tc.publicationDate); got != tc.want {
				t.Errorf("provablyBefore(%q) = %t, want %t", tc.publicationDate, got, tc.want)
			}
		})
	}
}
