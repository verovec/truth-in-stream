package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/service"
)

const correctionBody = `{"claim_text":"Le chômage a baissé en France.","verdict":"credible","reason":"La série officielle le confirme.","source_url":"https://www.insee.fr/serie"}`

// fakeClaimCorrectionService fails every call with err, or accepts it.
type fakeClaimCorrectionService struct{ err error }

func (f *fakeClaimCorrectionService) Correct(context.Context, string, domain.ClaimCorrection) error {
	return f.err
}

func (f *fakeClaimCorrectionService) Withdraw(context.Context, string, string) error {
	return f.err
}

func TestClaimCorrectionRoutesAreAdminOnly(t *testing.T) {
	t.Parallel()
	routes := []struct {
		method, path, body string
		adminCode          int
	}{
		{method: http.MethodPut, path: "/api/videos/v1/corrections", body: correctionBody, adminCode: http.StatusNoContent},
		{method: http.MethodDelete, path: "/api/videos/v1/corrections/key", adminCode: http.StatusNoContent},
	}
	server := newAuthedTestServer(globalTestAuth, nil)
	for _, route := range routes {
		for token, wantCode := range map[string]int{testAdminToken: route.adminCode, testGuestToken: http.StatusForbidden} {
			request := httptest.NewRequestWithContext(t.Context(), route.method, route.path, strings.NewReader(route.body))
			bearer(request, token)
			response := httptest.NewRecorder()
			server.ServeHTTP(response, request)
			if response.Code != wantCode {
				t.Errorf("%s %s with %s = %d, want %d", route.method, route.path, token, response.Code, wantCode)
			}
		}
	}
}

func TestCorrectClaimHandlerErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		body       string
		serviceErr error
		wantCode   int
		wantError  string
	}{
		{name: "malformed body", body: `{`, wantCode: http.StatusBadRequest, wantError: "invalid JSON body"},
		{name: "invalid correction", body: correctionBody, serviceErr: fmt.Errorf("%w: a reason is required", domain.ErrInvalidClaimCorrection), wantCode: http.StatusBadRequest, wantError: "a reason is required"},
		{name: "no analysis", body: correctionBody, serviceErr: domain.ErrVideoAnalysisNotFound, wantCode: http.StatusNotFound, wantError: "no stored analysis"},
		{name: "unknown claim", body: correctionBody, serviceErr: domain.ErrClaimNotFound, wantCode: http.StatusNotFound, wantError: "unknown claim"},
		{name: "store failure", body: correctionBody, serviceErr: errors.New("connection refused at 10.0.0.1"), wantCode: http.StatusInternalServerError, wantError: `"internal error"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			response := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/", strings.NewReader(tc.body))
			correctClaimHandler(&fakeClaimCorrectionService{err: tc.serviceErr})(response, request)
			if response.Code != tc.wantCode || !strings.Contains(response.Body.String(), tc.wantError) {
				t.Errorf("response = %d %s, want %d mentioning %q", response.Code, response.Body, tc.wantCode, tc.wantError)
			}
		})
	}
}

// correctionE2EStore holds one stored analysis and its corrections, returned
// together as the real store does.
type correctionE2EStore struct {
	speakerE2EStore
	corrections []domain.ClaimCorrection
}

func (s *correctionE2EStore) GetVideoAnalysis(ctx context.Context, videoID string) (domain.VideoAnalysis, error) {
	analysis, err := s.speakerE2EStore.GetVideoAnalysis(ctx, videoID)
	analysis.Corrections = s.corrections
	return analysis, err
}

func (s *correctionE2EStore) SaveClaimCorrection(_ context.Context, videoID string, correction domain.ClaimCorrection) error {
	if videoID != s.video.ID {
		return fmt.Errorf("unexpected video %q", videoID)
	}
	s.corrections = append(s.corrections, correction)
	return nil
}

func (s *correctionE2EStore) DeleteClaimCorrection(_ context.Context, videoID, claimKey string) error {
	if videoID != s.video.ID {
		return fmt.Errorf("unexpected video %q", videoID)
	}
	s.corrections = slices.DeleteFunc(s.corrections, func(correction domain.ClaimCorrection) bool { return correction.Key() == claimKey })
	return nil
}

// disputedClaimAnalysis is a stored analysis of one speaker whose only claim
// the pipeline judged disputed.
func disputedClaimAnalysis(t *testing.T) domain.VideoAnalysis {
	t.Helper()
	speech := domain.Segment{Speaker: "A", End: time.Minute, Text: "Le chômage a baissé."}
	payload, err := json.Marshal([]service.LiveEvent{
		{Kind: service.LiveEventSubtitle, ID: "s1", Segment: speech},
		{Kind: service.LiveEventClaims, ID: "s1", Segment: speech, Claims: []service.AtomicClaim{{ClaimID: "s1-0", Text: "Le chômage a baissé en France."}}},
		{Kind: service.LiveEventResult, ID: "s1", Segment: speech, ClaimID: "s1-0", ClaimStatus: service.ClaimStatusVerified, Source: service.SourceVerified, Verdict: &service.VerifiedVerdict{Verdict: service.VerdictDisputed}},
	})
	if err != nil {
		t.Fatalf("marshal events: %v", err)
	}
	return domain.VideoAnalysis{VideoID: "vid-1", SnapshotVersion: service.SnapshotVersion, Events: payload, Engine: []byte(`{}`), ClaimsTotal: 1, ClaimsDisputed: 1}
}

// correctionAPI calls the real mux, analysis reader, recap and corrector over one
// stored analysis.
type correctionAPI struct {
	t      *testing.T
	server http.Handler
}

func newCorrectionAPI(t *testing.T) correctionAPI {
	t.Helper()
	store := &correctionE2EStore{speakerE2EStore: speakerE2EStore{
		storedAnalysisStub: storedAnalysisStub{analysis: disputedClaimAnalysis(t)},
		video:              domain.Video{ID: "vid-1", Title: "Débat", AnalysisStatus: domain.VideoAnalysisComplete},
	}}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	reader, err := service.NewStoredAnalysisReader(store, store, logger)
	if err != nil {
		t.Fatalf("NewStoredAnalysisReader: %v", err)
	}
	recaps, err := service.NewRecapReader(store, reader, store)
	if err != nil {
		t.Fatalf("NewRecapReader: %v", err)
	}
	corrector, err := service.NewClaimCorrector(reader, store)
	if err != nil {
		t.Fatalf("NewClaimCorrector: %v", err)
	}
	videos := &fakeVideoService{playable: service.PlayableVideo{Video: store.video}}
	server := NewMux(
		service.NewHealthChecker(fakePinger{}), videos, reader, &fakeVideoAnalysisStarter{}, &fakeVideoSpeakerService{}, recaps, corrector,
		&fakeDocumentService{}, &fakeDocumentAnalyzer{}, &fakeYouTubeService{}, &fakeTVChannelService{}, &fakeTVRecordingService{},
		testTVHub(), stubLiveAnalyzer{}, nil, reader, nil, false, nil, "", globalTestAuth, logger,
	)
	return correctionAPI{t: t, server: server}
}

// call requests a path of the video as an admin and returns the body of a
// successful answer.
func (api correctionAPI) call(method, path, body string) string {
	api.t.Helper()
	return api.callAs(testAdminToken, method, path, body)
}

func (api correctionAPI) callAs(token, method, path, body string) string {
	api.t.Helper()
	request := httptest.NewRequestWithContext(api.t.Context(), method, "/api/videos/vid-1"+path, strings.NewReader(body))
	bearer(request, token)
	response := httptest.NewRecorder()
	api.server.ServeHTTP(response, request)
	if response.Code >= http.StatusMultipleChoices {
		api.t.Fatalf("%s %s = %d; body=%s", method, path, response.Code, response.Body)
	}
	return response.Body.String()
}

// read decodes the JSON answer of a GET into target.
func (api correctionAPI) read(path string, target any) {
	api.t.Helper()
	if err := json.Unmarshal([]byte(api.call(http.MethodGet, path, "")), target); err != nil {
		api.t.Fatalf("decode %s: %v", path, err)
	}
}

func (api correctionAPI) assertCounters(want analysisCountersJSON) {
	api.t.Helper()
	var analysis videoAnalysisResponse
	api.read("/analysis", &analysis)
	if diff := cmp.Diff(&want, analysis.Counters); diff != "" {
		api.t.Errorf("counters mismatch (-want +got):\n%s", diff)
	}
}

func TestCorrectingAClaimReachesEveryReader(t *testing.T) {
	t.Parallel()
	api := newCorrectionAPI(t)
	api.call(http.MethodPut, "/corrections", correctionBody)

	api.assertCounters(analysisCountersJSON{Total: 1, Credible: 1})
	analysis := api.call(http.MethodGet, "/analysis", "")
	if !strings.Contains(analysis, `"source_label":"www.insee.fr","source_url":"https://www.insee.fr/serie"`) {
		t.Errorf("the corrected claim does not show its source:\n%s", analysis)
	}
	// The pipeline's result carries a confidence score, the human's none.
	if results := strings.Count(analysis, `"type":"claim_result"`); results != 2 || strings.Count(analysis, `"confidence":`) != 1 {
		t.Errorf("want 2 results and only the pipeline's with a confidence score:\n%s", analysis)
	}

	var recap videoRecapResponse
	api.read("/recap", &recap)
	wantStatement := recapStatementJSON{
		ClaimID:   "s1-0",
		Verdict:   "credible",
		Corrected: true,
		Flags:     []string{},
		Quote:     "Le chômage a baissé.",
		Rationale: "La série officielle le confirme.",
		Sources:   []domain.Source{{Title: "www.insee.fr", URL: "https://www.insee.fr/serie"}},
	}
	if diff := cmp.Diff([]recapStatementJSON{wantStatement}, recap.Speakers[0].Credible); diff != "" {
		t.Errorf("recap statement mismatch (-want +got):\n%s", diff)
	}

	csv := api.call(http.MethodGet, "/export/claims.csv", "")
	pipelineRow := "verified,,verified,disputed"
	humanRow := "verified,,human,credible,,,,,La série officielle le confirme.,www.insee.fr <https://www.insee.fr/serie>,"
	if !strings.Contains(csv, pipelineRow) || !strings.Contains(csv, humanRow) {
		t.Errorf("CSV lacks the pipeline's row or the human's:\n%s", csv)
	}
}

func TestWithdrawingACorrectionRestoresThePipelineVerdict(t *testing.T) {
	t.Parallel()
	api := newCorrectionAPI(t)
	api.call(http.MethodPut, "/corrections", correctionBody)

	var analysis videoAnalysisResponse
	api.read("/analysis", &analysis)
	want := []claimCorrectionJSON{{
		ClaimKey:  domain.ClaimKey("Le chômage a baissé en France."),
		ClaimText: "Le chômage a baissé en France.",
		Verdict:   "credible",
		Reason:    "La série officielle le confirme.",
		SourceURL: "https://www.insee.fr/serie",
		Applied:   true,
	}}
	if diff := cmp.Diff(want, analysis.Corrections); diff != "" {
		t.Fatalf("listed corrections mismatch (-want +got):\n%s", diff)
	}

	api.call(http.MethodDelete, "/corrections/"+analysis.Corrections[0].ClaimKey, "")
	api.assertCounters(analysisCountersJSON{Total: 1, Disputed: 1})
}

func TestOnlyAnAdminReceivesTheListOfCorrections(t *testing.T) {
	t.Parallel()
	api := newCorrectionAPI(t)
	api.call(http.MethodPut, "/corrections", correctionBody)

	guestAnalysis := api.callAs(testGuestToken, http.MethodGet, "/analysis", "")
	if strings.Contains(guestAnalysis, `"corrections"`) {
		t.Errorf("a guest received the list of corrections:\n%s", guestAnalysis)
	}
	if !strings.Contains(guestAnalysis, `"source":"human"`) {
		t.Errorf("a guest did not receive the corrected verdict:\n%s", guestAnalysis)
	}
}
