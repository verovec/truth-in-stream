// Package claimdecomp is the LLM-backed adapter that splits one checkable speech
// unit into atomic, self-contained claims. It mirrors the codebase's existing
// "external API for the hard ML step" pattern (the stance and check-worthiness
// adapters): a downstream service depends on a small interface, and this package
// supplies the Anthropic-backed implementation.
//
// Decomposition runs on the smallest fast model (Haiku) at temperature zero and
// forces a single structured tool call rather than parsing free text - a list of
// claims is fragile under prose parsing, a forced tool call guarantees the
// schema. The shared transport lives in internal/llm; this package supplies only
// the prompt, tool schema, and result type.
//
// The step also doubles as a finer check-worthiness filter: non-factual
// fragments (opinions, hedges) are dropped, so a unit may decompose to an empty
// list (a valid result the caller turns into a single skip). On any model error
// the unit is returned verbatim as a single claim so the live path never stalls.
package claimdecomp

import (
	"context"
	"fmt"
	"strings"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/llm"
)

// defaultModel is the cheapest, fastest current Claude model, suitable for
// splitting one short unit into atomic claims. The config layer mirrors this
// default; the two must stay in sync.
const defaultModel = "claude-haiku-4-5-20251001"

// defaultMaxClaims caps the fan-out of a single unit. Most checkable utterances
// carry one to a few assertions; past this cap the model is told to keep the
// most check-worthy, so a rambling unit cannot flood the verify path.
const defaultMaxClaims = 4

// maxTokens bounds the structured reply: the model emits one tool call carrying
// a short list of one-sentence claims, so a modest cap keeps latency and cost
// down without truncating a realistic decomposition.
const maxTokens = 512

// toolName is the single tool the model is forced to call, so the claims always
// arrive as validated structured input rather than prose.
const toolName = "record_claims"

// systemPrompt frames the task narrowly: resolve coreference against the
// supplied context, drop non-factual fragments, and emit each surviving claim as
// a standalone declarative sentence in the statement's own words, because each new
// wording changes the search and then the verdict. It is deterministic and minimal -
// this is a decomposer, not a chat.
const systemPrompt = "You split one spoken statement into its atomic factual claims. " +
	"Each claim must be a single self-contained declarative sentence that survives on its own " +
	"outside the conversation: resolve every pronoun and contextual reference using the speaker " +
	"and recent context, naming the real subject explicitly. " +
	"The recent context is background for resolving references only - never extract a claim from it. " +
	"Emit one claim per distinct verifiable assertion. " +
	"Keep the statement's own words: when it already is one self-contained claim, copy it word for word; " +
	"otherwise change only what splitting it or resolving a reference requires. " +
	"For each claim also record its quote: the shortest contiguous run of the statement's exact words " +
	"that carries the claim's core - the decisive figure, date, name, or predicate being checked - " +
	"copied verbatim from the statement, never from the recent context, never paraphrased, never reworded. " +
	"Keep the quote tight: a handful of words, not the whole sentence, unless every word of the sentence " +
	"is load-bearing for the claim. " +
	"Drop anything that is not a verifiable public factual assertion - opinions, hedges, questions, " +
	"greetings, small talk, and sentence fragments are omitted entirely. " +
	"If the statement contains no verifiable factual claim, return an empty list. " +
	"Never invent claims the statement does not make. " +
	"When the statement carries more claims than requested, keep the most check-worthy and drop the rest. " +
	"Record the claims with the record_claims tool."

// systemPromptFR is the French counterpart of systemPrompt, used in the French/EU
// political fact-checking mode. The model reads French statements, resolves
// coreference, and emits French atomic claims; it is selected by
// domain.LocaleFrench. Every other locale keeps the English prompt, so English
// behavior is unchanged when French mode is off. It also instructs the model to
// emit claims in French, so the downstream verifier reasons in one language.
const systemPromptFR = "Tu decomposes un seul enonce parle en ses affirmations factuelles atomiques. " +
	"Chaque affirmation doit etre une seule phrase declarative autonome qui tient seule " +
	"hors de la conversation : resous chaque pronom et chaque reference contextuelle a l'aide du locuteur " +
	"et du contexte recent, en nommant explicitement le veritable sujet. " +
	"Le contexte recent sert uniquement a resoudre les references - n'en extrais jamais une affirmation. " +
	"Emets une affirmation pour chaque assertion verifiable. " +
	"Garde les mots de l'enonce : s'il est deja une seule affirmation autonome, recopie-le mot pour mot ; " +
	"sinon, ne change que ce qu'impose le decoupage ou la resolution d'une reference. " +
	"Pour chaque affirmation, enregistre aussi son quote : le plus court passage contigu des mots exacts " +
	"de l'enonce qui porte le coeur de l'affirmation - le chiffre, la date, le nom ou le fait decisif " +
	"qui est verifie - copie mot pour mot depuis l'enonce, jamais depuis le contexte recent, jamais " +
	"paraphrase, jamais reformule. " +
	"Garde le quote serre : quelques mots, pas la phrase entiere, sauf si chaque mot de la phrase " +
	"est indispensable a l'affirmation. " +
	"Ecris chaque affirmation en francais. " +
	"Ecarte tout ce qui n'est pas une assertion factuelle publique verifiable - les opinions, les formules prudentes, les questions, " +
	"les salutations, les conversations anodines et les fragments de phrase sont entierement omis. " +
	"Si l'enonce ne contient aucune affirmation factuelle verifiable, renvoie une liste vide. " +
	"N'invente jamais d'affirmations que l'enonce ne fait pas. " +
	"Lorsque l'enonce porte plus d'affirmations que demande, garde les plus verifiables et ecarte le reste. " +
	"Enregistre les affirmations avec l'outil record_claims."

// Config wires a Client. Provider selects the LLM backend (default Anthropic);
// APIKey/GeminiAPIKey/DeepSeekAPIKey are the per-provider secrets and come from the environment
// only; an empty Model lets the selected provider apply its own default model; MaxClaimsPerUnit defaults to
// defaultMaxClaims when not positive. Locale selects the prompt language: the
// default (English) keeps the English prompt and labels; domain.LocaleFrench
// prompts and emits claims in French.
type Config struct {
	Provider         llm.ProviderName
	APIKey           string
	GeminiAPIKey     string
	DeepSeekAPIKey   string
	Model            string
	MaxClaimsPerUnit int
	Locale           domain.Locale
}

// Input is one decomposition request: the unit to split, the speaker who said
// it, and recent prior context from the same conversation used to resolve
// coreference. Speaker and Context may be empty.
type Input struct {
	Text    string
	Speaker string
	Context string
}

// Client is the Anthropic-backed claim-decomposition adapter. locale is the
// single source for both the system prompt and the user-message labels, so the
// two cannot drift onto different languages.
type Client struct {
	llm       *llm.Client
	maxClaims int
	locale    domain.Locale
}

// New builds a Client, failing when no API key is supplied (the feature is gated
// off upstream when unconfigured, so reaching here without a key is a wiring
// error). Extra request options (e.g. a test base URL) are forwarded to the
// shared transport, so a caller can point the client at a fake server.
func New(cfg Config, opts ...llm.Option) (*Client, error) {
	maxClaims := cfg.MaxClaimsPerUnit
	if maxClaims <= 0 {
		maxClaims = defaultMaxClaims
	}
	client, err := llm.NewClient(llm.Config{
		Provider:       cfg.Provider,
		APIKey:         cfg.APIKey,
		GeminiAPIKey:   cfg.GeminiAPIKey,
		DeepSeekAPIKey: cfg.DeepSeekAPIKey,
		Model:          cfg.Model,
	}, opts...)
	if err != nil {
		return nil, fmt.Errorf("claimdecomp: %w", err)
	}
	return &Client{llm: client, maxClaims: maxClaims, locale: cfg.Locale}, nil
}

// promptFor selects the system prompt for the locale: the French prompt for
// domain.LocaleFrench, the English prompt for every other locale (including the
// default), so English behavior is unchanged when French mode is off. It mirrors
// the sibling checkworthy adapter's selection shape.
func promptFor(locale domain.Locale) string {
	if locale.IsFrench() {
		return systemPromptFR
	}
	return systemPrompt
}

// Claim is one decomposed atomic claim: the self-contained, coreference-resolved
// sentence the verifier judges, and the verbatim quote - the exact contiguous
// words of the source statement the claim was extracted from, so the client can
// highlight the precise words that were checked. Quote may be empty when the
// model failed to copy a verbatim span; the claim is still verified, it just
// cannot be anchored.
type Claim struct {
	Text  string
	Quote string
}

// claimItem is one entry of the forced tool's structured input.
type claimItem struct {
	Claim string `json:"claim"`
	Quote string `json:"quote"`
}

// result is the forced tool's structured input.
type result struct {
	Claims []claimItem `json:"claims"`
}

// Decompose splits in.Text into atomic, self-contained claims, resolving
// coreference against the speaker and recent context, each paired with the
// verbatim quote of the statement words it came from. It forces a single
// record_claims tool call so the result is always validated structured data.
//
// A blank unit short-circuits to an empty list without an LLM call: there is
// nothing to verify and the model could only hallucinate. An empty slice is also
// a valid result for a non-blank unit that carried no verifiable claim. On any
// failure (transport, missing tool block, malformed input) it degrades to a
// single claim holding the unit verbatim (its quote is the unit itself, which is
// trivially verbatim) and returns no error, so the live path never stalls on a
// decomposition failure. The returned slice is trimmed of blanks and capped at
// the configured MaxClaimsPerUnit.
func (c *Client) Decompose(ctx context.Context, in Input) []Claim {
	if strings.TrimSpace(in.Text) == "" {
		return []Claim{}
	}
	res, err := llm.Classify[result](ctx, c.llm, llm.Request{
		System:    promptFor(c.locale),
		User:      c.userMessage(in),
		MaxTokens: maxTokens,
		Tool: llm.Tool{
			Name:        toolName,
			Description: "Record the atomic, self-contained factual claims the statement makes, each with the verbatim statement words it came from.",
			Properties: map[string]any{
				"claims": map[string]any{
					"type":        "array",
					"description": "the atomic claims; empty when the statement makes no verifiable factual claim",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"claim": map[string]any{
								"type":        "string",
								"description": "the atomic claim, a standalone declarative sentence in the statement's own words, with coreference resolved",
							},
							"quote": map[string]any{
								"type":        "string",
								"description": "the shortest contiguous run of the statement's exact words expressing this claim, copied verbatim from the statement (never from the recent context, never paraphrased)",
							},
						},
						"required": []string{"claim", "quote"},
					},
					"maxItems": c.maxClaims,
				},
			},
			Required: []string{"claims"},
		},
	})
	if err != nil {
		return c.cleanClaims([]claimItem{{Claim: in.Text, Quote: in.Text}})
	}
	return c.cleanClaims(res.Claims)
}

// userMessage assembles the prompt body from the unit, its speaker, and recent
// context, including the cap so the model self-limits the fan-out. The labels
// match the prompt language so a French run reads as one coherent French prompt.
func (c *Client) userMessage(in Input) string {
	if c.locale.IsFrench() {
		return c.userMessageFR(in)
	}
	var b strings.Builder
	if in.Speaker != "" {
		fmt.Fprintf(&b, "Speaker: %s\n", in.Speaker)
	}
	if in.Context != "" {
		fmt.Fprintf(&b, "Recent context: %s\n", in.Context)
	}
	fmt.Fprintf(&b, "Return at most %d claims.\n\n", c.maxClaims)
	fmt.Fprintf(&b, "Statement: %s", in.Text)
	return b.String()
}

// userMessageFR is the French-labeled prompt body, used when the locale is
// French so the speaker, context, cap, and statement are all framed in French.
func (c *Client) userMessageFR(in Input) string {
	var b strings.Builder
	if in.Speaker != "" {
		fmt.Fprintf(&b, "Locuteur : %s\n", in.Speaker)
	}
	if in.Context != "" {
		fmt.Fprintf(&b, "Contexte recent : %s\n", in.Context)
	}
	fmt.Fprintf(&b, "Renvoie au plus %d affirmations.\n\n", c.maxClaims)
	fmt.Fprintf(&b, "Enonce : %s", in.Text)
	return b.String()
}

// cleanClaims trims surrounding whitespace, drops blanks, and enforces the cap
// as a deterministic backstop in case the model ignores the maxItems hint. A
// blank quote is kept as empty (the claim is still verifiable, just not
// anchorable); a blank claim drops the whole entry.
func (c *Client) cleanClaims(claims []claimItem) []Claim {
	cleaned := make([]Claim, 0, len(claims))
	for _, claim := range claims {
		text := strings.TrimSpace(claim.Claim)
		if text == "" {
			continue
		}
		cleaned = append(cleaned, Claim{Text: text, Quote: strings.TrimSpace(claim.Quote)})
		if len(cleaned) == c.maxClaims {
			break
		}
	}
	return cleaned
}
