package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
)

var debateDay = time.Date(2022, 4, 20, 0, 0, 0, 0, time.UTC)

// debateDateChunks is one chunk per rule of evidence_known_before, each with the
// answer the rule must give for a debate held on 2022-04-20.
var debateDateChunks = []struct {
	externalID        string
	source            string
	chunkIndex        int
	publishedAt       string
	metadata          map[string]any
	knownBeforeDebate bool
}{
	{externalID: "article-day-before", source: "vie-publique", publishedAt: "2022-04-19", knownBeforeDebate: true},
	{externalID: "article-debate-day", source: "vie-publique", publishedAt: "2022-04-20"},
	{externalID: "article-after", source: "vie-publique", publishedAt: "2022-05-01"},
	{externalID: "undated", source: "wikipedia"},

	{externalID: "question-answered-before", source: "an-questions", publishedAt: "2022-01-10", metadata: map[string]any{"date_reponse": "2022-03-01"}, knownBeforeDebate: true},
	{externalID: "question-answered-after", source: "an-questions", publishedAt: "2022-01-10", metadata: map[string]any{"date_reponse": "2022-06-01"}},
	{externalID: "question-closed-undated", source: "an-questions", publishedAt: "2022-01-10", metadata: map[string]any{"statut": "FIN_MANDAT"}},
	{externalID: "question-answered-undated", source: "an-questions", publishedAt: "2022-01-10", metadata: map[string]any{"repondue": true}},
	{externalID: "question-unanswered", source: "an-questions", publishedAt: "2022-01-10", metadata: map[string]any{"repondue": false}, knownBeforeDebate: true},
	{externalID: "question-pending-in-senate", source: "senat-questions", publishedAt: "2022-01-10", metadata: map[string]any{"statut": "En cours", "repondue": false}, knownBeforeDebate: true},
	{externalID: "question-malformed-answer-date", source: "an-questions", publishedAt: "2022-01-10", metadata: map[string]any{"date_reponse": "01/03/2022"}},
	{externalID: "amendment-settled-before", source: "an-amendements", publishedAt: "2022-01-10", metadata: map[string]any{"sort": "Adopté", "date_sort": "2022-01-20"}, knownBeforeDebate: true},
	{externalID: "amendment-settled-undated", source: "an-amendements", publishedAt: "2022-01-10", metadata: map[string]any{"sort": "Adopté"}},

	{externalID: "law-in-force", source: "legifrance", publishedAt: "2015-01-01", metadata: map[string]any{"etat": "VIGUEUR"}, knownBeforeDebate: true},
	{externalID: "law-repealed-since", source: "legifrance", publishedAt: "2015-01-01", metadata: map[string]any{"etat": "ABROGE"}},
	{externalID: "law-with-an-end", source: "legifrance", publishedAt: "2015-01-01", metadata: map[string]any{"etat": "VIGUEUR_AVEC_TERME"}},
	{externalID: "law-replaced-since", source: "legifrance", publishedAt: "2015-01-01", metadata: map[string]any{"etat": "MODIFIE"}},

	{externalID: "year-2020", source: domain.StatCorpus, chunkIndex: 202000, publishedAt: "2020-01-01", knownBeforeDebate: true},
	{externalID: "year-2021", source: domain.StatCorpus, chunkIndex: 202100, publishedAt: "2021-01-01"},
	{externalID: "month-2022-01", source: domain.StatCorpus, chunkIndex: 202201, publishedAt: "2022-01-01", knownBeforeDebate: true},
	{externalID: "month-2022-02", source: domain.StatCorpus, chunkIndex: 202202, publishedAt: "2022-02-01"},
	{externalID: "quarter-2021-q4", source: domain.StatCorpus, chunkIndex: 202124, publishedAt: "2021-10-01", knownBeforeDebate: true},
	{externalID: "quarter-2022-q1", source: domain.StatCorpus, chunkIndex: 202221, publishedAt: "2022-01-01"},
}

// TestEvidenceSearchesKeepOnlyWhatPredatesTheDebate checks every evidence search
// against the same corpus: with a debate date they return exactly the chunks
// known before it, and without one they return everything.
func TestEvidenceSearchesKeepOnlyWhatPredatesTheDebate(t *testing.T) {
	store := setupStore(t)
	allIDs, knownIDs := seedDebateDateChunks(t, store)
	binaryQuantized := *store
	binaryQuantized.bqMultiplier = 4

	searches := map[string]func(ctx context.Context) ([]domain.EvidenceHit, error){
		"vector": func(ctx context.Context) ([]domain.EvidenceHit, error) {
			return store.SearchEvidence(ctx, unitVec(0), len(allIDs), 0, nil)
		},
		"binary quantized": func(ctx context.Context) ([]domain.EvidenceHit, error) {
			return binaryQuantized.SearchEvidence(ctx, unitVec(0), len(allIDs), 0, nil)
		},
		"hybrid": func(ctx context.Context) ([]domain.EvidenceHit, error) {
			return store.SearchEvidenceHybrid(ctx, "chômage", unitVec(0), len(allIDs), len(allIDs), DefaultRRFConstant, 0, nil)
		},
	}
	for name, search := range searches {
		t.Run(name, func(t *testing.T) {
			assertEvidenceIDs(t.Context(), t, search, allIDs)
			assertEvidenceIDs(domain.WithDebateDate(t.Context(), debateDay), t, search, knownIDs)
		})
	}
}

func seedDebateDateChunks(t *testing.T, store *Store) (allIDs, knownIDs []string) {
	t.Helper()
	for _, c := range debateDateChunks {
		chunk := domain.EvidenceChunk{
			Source: c.source, ExternalID: c.externalID, ChunkIndex: c.chunkIndex,
			Title: c.externalID, URL: "https://example.test/" + c.externalID,
			Content: "Le chômage recule.", Kind: domain.EvidenceKindLead,
			Metadata: c.metadata, Embedding: unitVec(0),
		}
		if c.publishedAt != "" {
			publishedAt, err := time.Parse(time.DateOnly, c.publishedAt)
			if err != nil {
				t.Fatalf("parse %q: %v", c.publishedAt, err)
			}
			chunk.PublishedAt = &publishedAt
		}
		if err := store.UpsertEmbeddedChunk(t.Context(), chunk); err != nil {
			t.Fatalf("UpsertEmbeddedChunk(%s): %v", c.externalID, err)
		}
		allIDs = append(allIDs, c.externalID)
		if c.knownBeforeDebate {
			knownIDs = append(knownIDs, c.externalID)
		}
	}
	return allIDs, knownIDs
}

func assertEvidenceIDs(ctx context.Context, t *testing.T, search func(context.Context) ([]domain.EvidenceHit, error), want []string) {
	t.Helper()
	hits, err := search(ctx)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	got := make([]string, 0, len(hits))
	for _, hit := range hits {
		got = append(got, hit.ExternalID)
	}
	slices.Sort(got)
	want = slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Errorf("found %v\nwant  %v", got, want)
	}
}

func TestSearchPoliticalClaimsKeepsChecksPublishedBeforeTheDebate(t *testing.T) {
	store := setupStore(t)
	checkedAtByID := map[string]time.Time{
		"day-before":                    debateDay.AddDate(0, 0, -1),
		"debate-day":                    debateDay,
		"debate-day, midnight in Paris": debateDay.Add(-2 * time.Hour),
		"undated":                       {},
	}
	for id, checkedAt := range checkedAtByID {
		claim := politicalClaim(id, id, unitVec(0))
		claim.CheckedAt = checkedAt
		if err := store.UpsertPoliticalClaim(t.Context(), claim); err != nil {
			t.Fatalf("UpsertPoliticalClaim(%s): %v", id, err)
		}
	}

	matches, err := store.SearchPoliticalClaims(domain.WithDebateDate(t.Context(), debateDay), unitVec(0), 10, 0)
	if err != nil {
		t.Fatalf("SearchPoliticalClaims: %v", err)
	}
	if len(matches) != 1 || matches[0].ID != "day-before" {
		t.Errorf("matches = %+v, want only the check published the day before", matches)
	}
}

// TestScanForKeepsTheNearestFirstWithADebateDate guards the claim searches, which
// trust the first row to be the nearest.
func TestScanForKeepsTheNearestFirstWithADebateDate(t *testing.T) {
	sources := []string{domain.StatCorpus}
	tests := []struct {
		name       string
		sources    []string
		debateDate time.Time
		want       iterativeScan
	}{
		{name: "no filter", want: noIterativeScan},
		{name: "sources", sources: sources, want: relaxedScan},
		{name: "debate date", debateDate: debateDay, want: strictScan},
		{name: "sources and debate date", sources: sources, debateDate: debateDay, want: strictScan},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scanFor(tt.sources, dateValue(tt.debateDate)); got != tt.want {
				t.Errorf("scanFor = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSetVideoDebateDate(t *testing.T) {
	store := setupStore(t)
	video, err := store.CreateVideo(t.Context(), domain.Video{
		Title: "Débat", ObjectKey: "uploads/debat.mp4", ContentType: "video/mp4",
		Status: domain.VideoStatusReady, Kind: domain.VideoKindUpload,
	})
	if err != nil {
		t.Fatalf("CreateVideo: %v", err)
	}
	if !video.DebateDate.IsZero() {
		t.Errorf("a new video has debate date %v, want none", video.DebateDate)
	}

	for _, debateDate := range []time.Time{debateDay, {}} {
		if _, err := store.SetVideoDebateDate(t.Context(), video.ID, debateDate); err != nil {
			t.Fatalf("SetVideoDebateDate(%v): %v", debateDate, err)
		}
		stored, err := store.GetVideo(t.Context(), video.ID)
		if err != nil {
			t.Fatalf("GetVideo: %v", err)
		}
		if !stored.DebateDate.Equal(debateDate) {
			t.Errorf("stored debate date = %v, want %v", stored.DebateDate, debateDate)
		}
	}

	if _, err := store.SetVideoDebateDate(t.Context(), "11111111-1111-1111-1111-111111111111", debateDay); !errors.Is(err, domain.ErrVideoNotFound) {
		t.Errorf("unknown video: err = %v, want ErrVideoNotFound", err)
	}
}
