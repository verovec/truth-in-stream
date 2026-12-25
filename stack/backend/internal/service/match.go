package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
)

// QueryEmbedder is the slice of the embedding client the matcher needs:
// embedding retrieval queries (input_type=query). The claims were ingested
// with input_type=document; mixing the two sides up skews scores, so the
// matcher never sees the document method.
type QueryEmbedder interface {
	EmbedQueries(ctx context.Context, texts []string) ([][]float32, error)
}

// ClaimSearcher is the slice of the claim store the matcher needs:
// approximate nearest-neighbor retrieval over the curated claims corpus.
type ClaimSearcher interface {
	Search(ctx context.Context, query []float32, topK, efSearch int) ([]domain.ClaimMatch, error)
}

// EvidenceSearcher is the slice of the store the matcher needs for the
// Wikipedia corpus: approximate nearest-neighbor retrieval of supporting
// evidence. Kept separate from ClaimSearcher so the two corpora stay
// independently swappable.
type EvidenceSearcher interface {
	SearchEvidence(ctx context.Context, query []float32, topK, efSearch int, sources []string) ([]domain.EvidenceHit, error)
}

// HybridClaimSearcher is the optional lexical+vector capability of a claim
// store. A store that implements it lets the matcher fuse the vector search with
// a French lexical full-text search by Reciprocal Rank Fusion; text is the raw
// query for the lexical branch. It is a separate optional interface, not an
// addition to ClaimSearcher, so a store or test fake that only does vector
// search needs no change and the matcher transparently falls back to Search.
type HybridClaimSearcher interface {
	SearchHybrid(ctx context.Context, text string, query []float32, topK, lexicalK, rrfK, efSearch int) ([]domain.ClaimMatch, error)
}

// HybridEvidenceSearcher is the optional lexical+vector capability of the
// evidence store, the evidence-corpus companion to HybridClaimSearcher.
type HybridEvidenceSearcher interface {
	SearchEvidenceHybrid(ctx context.Context, text string, query []float32, topK, lexicalK, rrfK, efSearch int, sources []string) ([]domain.EvidenceHit, error)
}

// Reranker is the optional cross-encoder relevance stage of retrieval: given
// the query and the candidate passages, it returns the passage indexes in
// relevance order, best first. It decides which widened-pool candidates survive
// the final cut; it never changes scores or the final cosine ordering, the same
// division of labor the hybrid RRF fusion follows. It is a port so the Voyage
// client, a self-hosted model, or a test fake wire in interchangeably.
type Reranker interface {
	Rank(ctx context.Context, query string, documents []string) ([]int, error)
}

// MatcherOption customizes an optional Matcher capability at construction.
type MatcherOption func(*Matcher)

// WithReranker enables rerank selection: retrieval widens each corpus's
// candidate pool to RerankCandidates and the reranker picks which candidates
// survive the MaxResults cut. The stage is fail-open - any reranker error,
// timeout, or malformed order keeps the fused cosine selection - and the
// logger records those fallbacks so a silently degraded reranker is visible.
func WithReranker(r Reranker, logger *slog.Logger) MatcherOption {
	return func(m *Matcher) {
		m.reranker = r
		m.logger = logger
	}
}

// ErrEmptySegment is returned when a segment contains no text to match.
var ErrEmptySegment = errors.New("service: segment text is empty")

// ErrEmptyEmbedding is returned when a vector-based match is asked to search
// against a nil or empty query embedding, which no store could compare against.
var ErrEmptyEmbedding = errors.New("service: query embedding is empty")

// Match is one fact-check hit for a transcript segment. Kind tells a curated
// claim (with Verdict and Sources) from Wikipedia evidence (with Article and no
// verdict). Text is the matched reference text - the claim statement or the
// article excerpt. WikiKind is the chunk classification of an evidence hit (lead
// or body), empty for a claim; confidence scoring weights evidence by it. Score
// is cosine similarity in [-1, 1]; higher is more similar.
//
// EvidenceID is the passage's stable source coordinate (domain.ComposeEvidenceID
// over kind + source id + chunk index): a curated claim's own id at chunk 0, a
// Wikipedia chunk's page id and chunk index. It lets a downstream verifier cite
// a passage by id and have that citation round-trip back to the exact source row
// via domain.ParseEvidenceID.
type Match struct {
	Kind       domain.MatchKind
	ClaimID    string
	Text       string
	Verdict    domain.Verdict
	Sources    []domain.Source
	Article    domain.Article
	WikiKind   domain.EvidenceChunkKind
	EvidenceID string
	Score      float64
	// PublishedAt is the evidence passage's publication date when the corpus
	// knows one, nil for undated sources and curated claims.
	PublishedAt *time.Time
}

// MatcherConfig bounds a Matcher. TopK and ScoreThreshold govern the curated
// claims corpus; EvidenceTopK and EvidenceThreshold govern the Wikipedia corpus
// (a higher evidence threshold is sensible since that corpus is far larger).
// EvidenceTopK 0 disables evidence retrieval entirely. MaxResults caps the
// merged, similarity-ranked output. EmbedConcurrency caps in-flight embedding
// API calls across all segments; Timeout bounds one segment end to end.
//
// ConfidenceClusterSize caps how many of the strongest matches feed the
// corroboration score; ConfidenceLeadWeight and ConfidenceBodyWeight scale a
// Wikipedia evidence hit's weight by its chunk kind (a lead summary outweighs
// buried body prose). Both weights live in [0, 1] - a curated claim is the unit
// weight and evidence corroborates no more strongly than that.
type MatcherConfig struct {
	TopK                  int
	ScoreThreshold        float64
	EvidenceTopK          int
	EvidenceThreshold     float64
	MaxResults            int
	EmbedConcurrency      int
	Timeout               time.Duration
	ConfidenceClusterSize int
	ConfidenceLeadWeight  float64
	ConfidenceBodyWeight  float64

	// HybridSearch fuses a French lexical full-text branch with the vector
	// branch by Reciprocal Rank Fusion when the store supports it (a store that
	// does not falls back to pure vector search). LexicalTopK bounds the lexical
	// candidate pool per corpus and RRFK is the fusion smoothing constant.
	HybridSearch bool
	LexicalTopK  int
	RRFK         int

	// ClaimsEfSearch and EvidenceEfSearch are the per-corpus HNSW ef_search values
	// threaded into each corpus's search through the store's per-query searchTuned
	// plumbing. 0 keeps the store's session default (the long-standing hot-path
	// behavior); a positive value raises that corpus's candidate list, trading
	// latency for recall independently per corpus. Both must be non-negative.
	ClaimsEfSearch   int
	EvidenceEfSearch int

	// RerankCandidates widens each corpus's retrieval to this many candidates
	// when a Reranker is wired (WithReranker), so the reranker has a pool to
	// select from; corpus thresholds still apply, so widening never admits a
	// below-threshold passage. RerankTimeout bounds the rerank call inside the
	// segment's own timeout; on expiry the fused order stands. Both are ignored
	// (and unvalidated) without a reranker.
	RerankCandidates int
	RerankTimeout    time.Duration

	// RecencyHalfLife, when positive, decays a dated evidence hit's
	// corroboration weight by half per half-life of age. 0 (the default) keeps
	// scoring untouched; undated evidence is never decayed either way.
	RecencyHalfLife time.Duration
}

func (c MatcherConfig) validate() error {
	switch {
	case c.TopK < 1 || c.TopK > math.MaxInt32:
		return fmt.Errorf("service: matcher topK must be in [1, %d], got %d", math.MaxInt32, c.TopK)
	case !domain.ValidCosineThreshold(c.ScoreThreshold):
		return fmt.Errorf("service: matcher score threshold %v outside cosine similarity range [-1, 1]", c.ScoreThreshold)
	case c.EvidenceTopK < 0 || c.EvidenceTopK > math.MaxInt32:
		return fmt.Errorf("service: matcher evidence topK must be in [0, %d], got %d", math.MaxInt32, c.EvidenceTopK)
	case !(c.EvidenceThreshold >= -1 && c.EvidenceThreshold <= 1):
		return fmt.Errorf("service: matcher evidence threshold %v outside cosine similarity range [-1, 1]", c.EvidenceThreshold)
	case c.MaxResults < 1 || c.MaxResults > math.MaxInt32:
		return fmt.Errorf("service: matcher max results must be in [1, %d], got %d", math.MaxInt32, c.MaxResults)
	case c.EmbedConcurrency < 1:
		return fmt.Errorf("service: matcher embed concurrency must be at least 1, got %d", c.EmbedConcurrency)
	case c.Timeout <= 0:
		return fmt.Errorf("service: matcher timeout must be positive, got %s", c.Timeout)
	case c.ConfidenceClusterSize < 1 || c.ConfidenceClusterSize > math.MaxInt32:
		return fmt.Errorf("service: matcher confidence cluster size must be in [1, %d], got %d", math.MaxInt32, c.ConfidenceClusterSize)
	case !validWeight(c.ConfidenceLeadWeight):
		return fmt.Errorf("service: matcher confidence lead weight %v outside [0, 1]", c.ConfidenceLeadWeight)
	case !validWeight(c.ConfidenceBodyWeight):
		return fmt.Errorf("service: matcher confidence body weight %v outside [0, 1]", c.ConfidenceBodyWeight)
	case c.HybridSearch && (c.LexicalTopK < 1 || c.LexicalTopK > math.MaxInt32):
		return fmt.Errorf("service: matcher lexical topK must be in [1, %d] when hybrid search is on, got %d", math.MaxInt32, c.LexicalTopK)
	case c.HybridSearch && c.RRFK < 1:
		return fmt.Errorf("service: matcher RRF constant must be at least 1 when hybrid search is on, got %d", c.RRFK)
	case c.ClaimsEfSearch < 0:
		return fmt.Errorf("service: matcher claims ef_search must be non-negative, got %d", c.ClaimsEfSearch)
	case c.EvidenceEfSearch < 0:
		return fmt.Errorf("service: matcher evidence ef_search must be non-negative, got %d", c.EvidenceEfSearch)
	case c.RecencyHalfLife < 0:
		return fmt.Errorf("service: matcher recency half-life must be non-negative, got %s", c.RecencyHalfLife)
	}
	return nil
}

// validWeight reports whether w is a usable corroboration weight: a real number
// in [0, 1]. The inverted comparison also rejects NaN, which would otherwise
// poison every score it touched.
func validWeight(w float64) bool {
	return w >= 0 && w <= 1
}

// Matcher turns transcript segments into ranked fact-check matches: embed the
// segment as a retrieval query, search both the curated claims and the
// Wikipedia evidence corpora, keep hits at or above each corpus's threshold,
// and merge them by similarity into a single ranked, capped result.
type Matcher struct {
	embedder QueryEmbedder
	claims   ClaimSearcher
	evidence EvidenceSearcher
	cfg      MatcherConfig
	embedSem chan struct{}
	reranker Reranker
	logger   *slog.Logger
}

// NewMatcher builds a Matcher over the given embedder and corpora, failing on a
// configuration that would make matching meaningless.
func NewMatcher(embedder QueryEmbedder, claims ClaimSearcher, evidence EvidenceSearcher, cfg MatcherConfig, opts ...MatcherOption) (*Matcher, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	m := &Matcher{
		embedder: embedder,
		claims:   claims,
		evidence: evidence,
		cfg:      cfg,
		embedSem: make(chan struct{}, cfg.EmbedConcurrency),
	}
	for _, opt := range opts {
		opt(m)
	}
	if m.reranker != nil {
		switch {
		case cfg.RerankCandidates < 1 || cfg.RerankCandidates > math.MaxInt32:
			return nil, fmt.Errorf("service: matcher rerank candidates must be in [1, %d], got %d", math.MaxInt32, cfg.RerankCandidates)
		case cfg.RerankTimeout <= 0:
			return nil, fmt.Errorf("service: matcher rerank timeout must be positive, got %s", cfg.RerankTimeout)
		}
	}
	return m, nil
}

// MatchSegment embeds segment text once, searches both corpora, and returns the
// merged matches ranked by similarity (most similar first), each corpus filtered
// by its own threshold and the whole capped at MaxResults. The returned matches
// slice is empty (never nil) when nothing clears either threshold. It also
// returns the query embedding it computed, so a caller can reuse that vector
// rather than embed the same text again.
func (m *Matcher) MatchSegment(ctx context.Context, segment string) ([]Match, []float32, error) {
	if strings.TrimSpace(segment) == "" {
		return nil, nil, ErrEmptySegment
	}

	ctx, cancel := context.WithTimeout(ctx, m.cfg.Timeout)
	defer cancel()

	query, err := m.embedSegment(ctx, segment)
	if err != nil {
		return nil, nil, err
	}
	return m.matchSegmentVec(ctx, segment, query)
}

// MatchSegmentVec is MatchSegment with the query embedding supplied by the
// caller, so a stage that has already embedded the text (the legacy path's
// coverage gate) can search both corpora without a second embedding round-trip.
// It applies the matcher's own timeout, searches both corpora against the given
// vector, and returns the merged ranked matches plus the same vector, so the
// return shape is identical to MatchSegment. It rejects an empty segment or a
// nil vector, the two states that would make a search meaningless.
func (m *Matcher) MatchSegmentVec(ctx context.Context, segment string, query []float32) ([]Match, []float32, error) {
	if strings.TrimSpace(segment) == "" {
		return nil, nil, ErrEmptySegment
	}
	if len(query) == 0 {
		return nil, nil, fmt.Errorf("service: match segment: %w", ErrEmptyEmbedding)
	}
	ctx, cancel := context.WithTimeout(ctx, m.cfg.Timeout)
	defer cancel()
	return m.matchSegmentVec(ctx, segment, query)
}

// matchSegmentVec searches both corpora against an already-embedded query and
// merges the hits, ranked by similarity and capped at MaxResults. It is the
// shared core of MatchSegment (which embeds first) and MatchSegmentVec (which is
// handed the vector), so both paths produce byte-for-byte identical results for
// the same query. It assumes the caller has applied the timeout and validated
// the inputs.
func (m *Matcher) matchSegmentVec(ctx context.Context, segment string, query []float32) ([]Match, []float32, error) {
	matches, err := m.claimMatches(ctx, segment, query)
	if err != nil {
		return nil, nil, err
	}
	evidence, err := m.evidenceMatches(ctx, segment, query)
	if err != nil {
		return nil, nil, err
	}
	matches = append(matches, evidence...)

	// Stable sort by descending score; appending claims before evidence makes
	// claims win ties, preferring a curated verdict over supporting context.
	sort.SliceStable(matches, func(i, j int) bool {
		return matches[i].Score > matches[j].Score
	})
	reranked := m.reranker != nil
	matches = m.rerankSelect(ctx, segment, matches)
	if len(matches) > m.cfg.MaxResults {
		matches = matches[:m.cfg.MaxResults]
	}
	if reranked {
		// Rerank selection may have reordered the survivors; the returned
		// contract stays cosine-descending (the same rule hybrid fusion follows:
		// the extra signal picks who survives, cosine similarity orders them),
		// so downstream consumers of score order are untouched.
		sort.SliceStable(matches, func(i, j int) bool {
			return matches[i].Score > matches[j].Score
		})
	}
	return matches, query, nil
}

// rerankSelect reorders the fused candidates by cross-encoder relevance so the
// MaxResults cut keeps the most relevant passages instead of the raw nearest.
// Without a reranker, or when the pool already fits the cut, it is a no-op. It
// is fail-open by design: an error, a timeout, or a malformed order logs and
// keeps the fused cosine order, so reranking can never lose a verdict.
func (m *Matcher) rerankSelect(ctx context.Context, segment string, matches []Match) []Match {
	if m.reranker == nil || len(matches) <= m.cfg.MaxResults {
		return matches
	}
	docs := make([]string, len(matches))
	for i, match := range matches {
		docs[i] = match.Text
	}
	rctx, cancel := context.WithTimeout(ctx, m.cfg.RerankTimeout)
	defer cancel()
	order, err := m.reranker.Rank(rctx, segment, docs)
	if err != nil {
		m.rerankWarn("rerank failed; keeping fused order", err)
		return matches
	}
	if !validPermutation(order, len(matches)) {
		m.rerankWarn("rerank order invalid; keeping fused order", nil)
		return matches
	}
	reranked := make([]Match, len(matches))
	for rank, idx := range order {
		reranked[rank] = matches[idx]
	}
	return reranked
}

func (m *Matcher) rerankWarn(msg string, err error) {
	if m.logger == nil {
		return
	}
	if err != nil {
		m.logger.Warn(msg, slog.String("error", err.Error()))
		return
	}
	m.logger.Warn(msg)
}

// validPermutation reports whether order is a full permutation of [0, n): the
// only shape that can reorder the candidate slice without dropping or
// duplicating a passage.
func validPermutation(order []int, n int) bool {
	if len(order) != n {
		return false
	}
	seen := make([]bool, n)
	for _, idx := range order {
		if idx < 0 || idx >= n || seen[idx] {
			return false
		}
		seen[idx] = true
	}
	return true
}

// Confidence aggregates a matched cluster into the statement's corroboration
// score, using the matcher's configured cluster cap and chunk-kind weights. It
// is pure over the supplied matches - the cluster MatchSegment already returned -
// and runs no further retrieval.
func (m *Matcher) Confidence(matches []Match) domain.Confidence {
	return computeConfidence(matches, m.confidenceParams())
}

// Contributions returns, in match order, the stance-bearing weight each match
// added to the cluster's Confidence, under the same cluster cap and chunk-kind
// weights the score uses. It is the per-match companion to Confidence: a caller
// can attach each weight to its match so the corroboration score is explainable
// down to the evidence that produced it. The result has one entry per input
// match.
func (m *Matcher) Contributions(matches []Match) []float64 {
	return matchContributions(matches, m.confidenceParams())
}

// confidenceParams snapshots the matcher's scoring parameters with the current
// time, so Confidence and Contributions computed together see one clock.
func (m *Matcher) confidenceParams() confidenceParams {
	return confidenceParams{
		clusterSize:     m.cfg.ConfidenceClusterSize,
		leadWeight:      m.cfg.ConfidenceLeadWeight,
		bodyWeight:      m.cfg.ConfidenceBodyWeight,
		recencyHalfLife: m.cfg.RecencyHalfLife,
		now:             time.Now(),
	}
}

// claimMatches retrieves and threshold-filters curated claim hits. It runs the
// hybrid lexical+vector search when enabled and the store supports it, otherwise
// the pure vector search; both return hits nearest-first, so the threshold loop
// below is identical either way. Curated claims are undated, so none can be
// proven to predate a debate: they are skipped when the run has a debate date.
func (m *Matcher) claimMatches(ctx context.Context, segment string, query []float32) ([]Match, error) {
	if !domain.DebateDateFrom(ctx).IsZero() {
		return nil, nil
	}
	hits, err := m.searchClaims(ctx, segment, query)
	if err != nil {
		return nil, fmt.Errorf("service: search claims: %w", err)
	}
	matches := make([]Match, 0, len(hits))
	for _, h := range hits {
		score := 1 - float64(h.Distance)
		if score < m.cfg.ScoreThreshold {
			// Hits arrive nearest first, so everything after this is weaker.
			break
		}
		matches = append(matches, Match{
			Kind:       domain.MatchKindClaim,
			ClaimID:    h.ID,
			Text:       h.Text,
			Verdict:    h.Verdict,
			Sources:    h.Sources,
			EvidenceID: domain.ComposeEvidenceID(domain.MatchKindClaim, h.ID, 0),
			Score:      score,
		})
	}
	return matches, nil
}

// evidenceMatches retrieves and threshold-filters Wikipedia evidence hits. It is
// a no-op (empty result, no query) when evidence retrieval is disabled. Like
// claimMatches it runs the hybrid search when enabled and supported, otherwise
// the pure vector search.
func (m *Matcher) evidenceMatches(ctx context.Context, segment string, query []float32) ([]Match, error) {
	if m.cfg.EvidenceTopK == 0 {
		return nil, nil
	}
	hits, err := m.searchEvidence(ctx, segment, query)
	if err != nil {
		return nil, fmt.Errorf("service: search evidence: %w", err)
	}
	matches := make([]Match, 0, len(hits))
	for _, h := range hits {
		score := 1 - float64(h.Distance)
		if score < m.cfg.EvidenceThreshold {
			// Hits arrive nearest first, so everything after this is weaker.
			break
		}
		matches = append(matches, Match{
			Kind:        domain.MatchKindEvidence,
			Text:        h.Content,
			Article:     domain.Article{Title: h.Title, URL: h.URL},
			WikiKind:    h.Kind,
			PublishedAt: h.PublishedAt,
			// The source coordinate is (source, external_id): external_id is unique
			// only within a source, so composing on external_id alone would collide
			// two sources that share a page-id space (a wiki corpus and its crawl),
			// dropping one as a duplicate downstream. source has no ':' so it
			// round-trips through ParseEvidenceID's kind:source:chunk split.
			EvidenceID: domain.ComposeEvidenceID(domain.MatchKindEvidence, h.Source+"/"+h.ExternalID, h.ChunkIndex),
			Score:      score,
		})
	}
	return matches, nil
}

// searchClaims runs the curated-claims retrieval: the hybrid lexical+vector
// search when hybrid is configured and the store implements it, the pure vector
// search otherwise. The fallback keeps hybrid additive - a store or fake without
// the capability is transparently vector-only.
func (m *Matcher) searchClaims(ctx context.Context, segment string, query []float32) ([]domain.ClaimMatch, error) {
	topK := m.widenedK(m.cfg.TopK)
	if m.cfg.HybridSearch {
		if hs, ok := m.claims.(HybridClaimSearcher); ok {
			return hs.SearchHybrid(ctx, segment, query, topK, m.cfg.LexicalTopK, m.cfg.RRFK, m.cfg.ClaimsEfSearch)
		}
	}
	return m.claims.Search(ctx, query, topK, m.cfg.ClaimsEfSearch)
}

// searchEvidence is searchClaims over the evidence corpus.
func (m *Matcher) searchEvidence(ctx context.Context, segment string, query []float32) ([]domain.EvidenceHit, error) {
	topK := m.widenedK(m.cfg.EvidenceTopK)
	if m.cfg.HybridSearch {
		if hs, ok := m.evidence.(HybridEvidenceSearcher); ok {
			return hs.SearchEvidenceHybrid(ctx, segment, query, topK, m.cfg.LexicalTopK, m.cfg.RRFK, m.cfg.EvidenceEfSearch, nil)
		}
	}
	return m.evidence.SearchEvidence(ctx, query, topK, m.cfg.EvidenceEfSearch, nil)
}

// widenedK raises a corpus's candidate count to the rerank pool size when a
// reranker is wired, so relevance has real candidates to choose among. Without
// a reranker the configured k stands, keeping the rerank-off path byte-identical.
func (m *Matcher) widenedK(k int) int {
	if m.reranker == nil || m.cfg.RerankCandidates <= k {
		return k
	}
	return m.cfg.RerankCandidates
}

// embedSegment embeds one segment as a retrieval query under the shared
// concurrency cap. The semaphore is the matcher's only addition over the shared
// embedQuery helper.
func (m *Matcher) embedSegment(ctx context.Context, segment string) ([]float32, error) {
	select {
	case m.embedSem <- struct{}{}:
		defer func() { <-m.embedSem }()
	case <-ctx.Done():
		return nil, fmt.Errorf("service: waiting for embed slot: %w", ctx.Err())
	}
	return embedQuery(ctx, m.embedder, segment)
}

// embedQuery embeds one text as a retrieval query and verifies it lives in the
// pinned vector space; a dimension mismatch means the embedder disagrees with
// the store and any distance would be garbage. It is the single home of that
// invariant, shared by the matcher and the precheck coverage stage.
func embedQuery(ctx context.Context, embedder QueryEmbedder, text string) ([]float32, error) {
	vecs, err := embedder.EmbedQueries(ctx, []string{text})
	if err != nil {
		return nil, fmt.Errorf("service: embed query: %w", err)
	}
	if len(vecs) != 1 {
		return nil, fmt.Errorf("service: embed query: got %d embeddings, want 1", len(vecs))
	}
	if len(vecs[0]) != domain.EmbeddingDim {
		return nil, fmt.Errorf("service: embed query: embedding has %d dims, want %d", len(vecs[0]), domain.EmbeddingDim)
	}
	return vecs[0], nil
}
