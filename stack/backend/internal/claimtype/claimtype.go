// Package claimtype is the LLM-backed adapter that tags one atomic French
// political claim with its type, and with the official statistic and country that
// settle it, if any, so the verify path can route it to the right
// source (statistics to stats sources, voting claims to voting records,
// attributions to press) and hold non-verifiable claims away from live
// verification. It mirrors the codebase's existing "external API for the hard ML
// step" pattern (the stance, check-worthiness, and claim-decomposition
// adapters): a downstream service depends on a small interface, and this package
// supplies the Anthropic-backed implementation.
//
// Classification runs on the smallest fast model (Haiku) at temperature zero and
// forces a single structured tool call with enum-constrained values rather than
// parsing free text - a one-word reply is fragile under load, a forced tool call
// guarantees the schema. The shared transport lives in internal/llm; this package
// supplies only the prompt, tool schema, and result type.
//
// The step doubles as a second check-worthiness filter: opinion and promise are
// their own types, distinct from the verifiable ones (see Type.Verifiable). On
// any model error the claim degrades to a safe generic type so the live path
// never stalls on a classification failure.
package claimtype

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/verovec/truth-in-stream/backend/internal/llm"
)

// Type is the claim-type label that drives source routing.
type Type string

// The claim-type enum. The first five are verifiable against an external
// source; promise and opinion are not, and routing holds them away from live
// verification (see Verifiable).
const (
	// Statistic is a quantitative assertion (a figure, rate, count, or share).
	Statistic Type = "statistic"
	// VotingRecord is a claim about how a named person or group voted.
	VotingRecord Type = "voting-record"
	// Attribution is a claim that a named person said or wrote something.
	Attribution Type = "attribution"
	// Causal is a claim that one thing caused or led to another.
	Causal Type = "causal"
	// Comparative is a claim that ranks or compares two or more things.
	Comparative Type = "comparative"
	// Promise is a pledge of future action; it cannot be verified against
	// present evidence and is routed away from live verification.
	Promise Type = "promise"
	// Opinion is a value judgment or subjective assessment with no factual
	// truth value; it is routed away from live verification.
	Opinion Type = "opinion"
)

// DefaultType is the safe generic type used when the model errors or returns a
// value outside the enum. Causal is a verifiable type, so a misclassified claim
// still reaches the verify path rather than being silently dropped as
// non-verifiable.
const DefaultType = Causal

// noIndicator is the model's answer when no official statistic settles the claim.
const noIndicator = "aucun"

// Classification is what the model says of one claim, as the forced tool's structured input.
// Only the type is checked here: officialstats ignores an indicator or a country it does not
// know.
type Classification struct {
	Type Type `json:"claim_type"`
	// Indicator is the official statistic that settles the claim, or empty when none does.
	Indicator string `json:"indicator"`
	// Country is the foreign country that the claim mentions, or else France.
	Country string `json:"country"`
}

// typeNames are the types offered to the model, and the only ones accepted from it. They are
// strings because the Gemini adapter of internal/llm only reads a []string enum.
var typeNames = []string{
	string(Statistic),
	string(VotingRecord),
	string(Attribution),
	string(Causal),
	string(Comparative),
	string(Promise),
	string(Opinion),
}

// Verifiable reports whether a claim of this type can be checked against an
// external source. Promise (a future pledge) and Opinion (a value judgment) are
// not verifiable; every other type is. Routing uses this to hold non-verifiable
// claims away from live verification.
func (t Type) Verifiable() bool {
	return t != Promise && t != Opinion
}

// defaultModel is the cheapest, fastest current Claude model, suitable for a
// single-label classification over one short claim. The config layer mirrors
// this default; the two must stay in sync.
const defaultModel = "claude-haiku-4-5-20251001"

// maxTokens bounds the structured reply: the model emits one tool call carrying
// three enum values, so a tight cap keeps latency and cost down.
const maxTokens = 256

// toolName is the single tool the model is forced to call, so the verdict always
// arrives as validated structured input rather than prose.
const toolName = "record_claim_type"

// systemPrompt frames the task in French: classify one claim into exactly one
// type from the fixed set. It is deterministic and minimal - this is a
// classifier, not a chat - and it spells out each type so the model separates
// promises and opinions from the verifiable types.
const systemPrompt = "Tu classes une affirmation politique française dans exactement un type parmi cette liste fermée :\n" +
	"- statistic : une affirmation chiffrée (un chiffre, un taux, un nombre, une part, un montant), ou l'évolution d'un chiffre.\n" +
	"- voting-record : une affirmation sur la façon dont une personne ou un groupe nommé a voté.\n" +
	"- attribution : une affirmation selon laquelle une personne nommée a dit, écrit ou promis quelque chose.\n" +
	"- causal : une affirmation selon laquelle une chose en a causé ou entraîné une autre.\n" +
	"- comparative : une affirmation qui classe ou compare deux choses ou plus.\n" +
	"- promise : un engagement d'action future, qui ne peut pas être vérifié contre des faits présents.\n" +
	"- opinion : un jugement de valeur ou une appréciation subjective, sans valeur de vérité factuelle.\n" +
	"Choisis le type le plus précis qui correspond à l'affirmation. " +
	"Une promesse ou une opinion ne doit jamais être classée comme un type vérifiable.\n" +
	indicatorInstructions + countryInstructions +
	"Enregistre ta décision avec l'outil record_claim_type."

// indicatorInstructions refuse anything narrower than a whole country and a whole year,
// which the official figure would not measure.
const indicatorInstructions = `Choisis aussi l'indicateur officiel qui mesure exactement ce dont parle l'affirmation, pour toute la population d'un pays et sur des années entières. Garde-le quand l'affirmation compare des années ou des pays.
Réponds « ` + noIndicator + ` » dès que l'affirmation porte sur autre chose :
- une partie de la population (femmes, seniors, enfants) qu'aucun indicateur ne nomme ;
- une région ou une ville ;
- un mois ou un trimestre ;
- un pays que l'outil ne propose pas ;
- un montant en euros ;
- un rang parmi les pays (« le plus élevé d'Europe ») ;
- une notion voisine (dette des ménages, prix alimentaires).
`

const countryInstructions = `Indique enfin le pays étranger (ou l'Union européenne) dont parle l'affirmation ou auquel elle compare la France, le premier si elle en nomme plusieurs. Si elle n'en nomme aucun, indique « France ».
`

// Config wires a Client. Provider selects the LLM backend (default Anthropic);
// APIKey/GeminiAPIKey/DeepSeekAPIKey are the per-provider secrets and come from the environment
// only; an empty Model lets the selected provider apply its own default model.
type Config struct {
	Provider       llm.ProviderName
	APIKey         string
	GeminiAPIKey   string
	DeepSeekAPIKey string
	Model          string
	// Indicators and Countries are the names the model chooses from.
	Indicators []string
	Countries  []string
}

// Client is the Anthropic-backed claim-type classifier adapter.
type Client struct {
	llm  *llm.Client
	tool llm.Tool
}

// New builds a Client, failing when no API key, indicator or country is supplied (the
// feature is gated off upstream when unconfigured, so reaching here without one is a
// wiring error). Extra request options (e.g. a test base URL) are forwarded to the
// shared transport, so a caller can point the client at a fake server.
func New(cfg Config, opts ...llm.Option) (*Client, error) {
	if len(cfg.Indicators) == 0 || len(cfg.Countries) == 0 {
		return nil, errors.New("claimtype: no indicator or country to choose from")
	}
	client, err := llm.NewClient(llm.Config{
		Provider:       cfg.Provider,
		APIKey:         cfg.APIKey,
		GeminiAPIKey:   cfg.GeminiAPIKey,
		DeepSeekAPIKey: cfg.DeepSeekAPIKey,
		Model:          cfg.Model,
	}, opts...)
	if err != nil {
		return nil, fmt.Errorf("claimtype: %w", err)
	}
	return &Client{llm: client, tool: classificationTool(cfg.Indicators, cfg.Countries)}, nil
}

// classificationTool is the forced tool whose input is a Classification.
func classificationTool(indicators, countries []string) llm.Tool {
	return llm.Tool{
		Name:        toolName,
		Description: "Enregistre le type de l'affirmation politique et l'indicateur officiel qui la mesure.",
		Properties: map[string]any{
			"claim_type": choice("le type de l'affirmation", typeNames),
			"indicator":  choice("l'indicateur officiel qui mesure l'affirmation", append([]string{noIndicator}, indicators...)),
			"country":    choice("le pays", countries),
		},
		Required: []string{"claim_type", "indicator", "country"},
	}
}

// choice is the schema of a field whose value is one of values.
func choice(description string, values []string) map[string]any {
	return map[string]any{"type": "string", "description": description, "enum": values}
}

// Classify tags claim with its type and the official statistic that settles it, if any.
//
// It never fails: a blank claim, or an answer that is missing or malformed, gets DefaultType, so
// the live path never stalls on a classification.
func (c *Client) Classify(ctx context.Context, claim string) Classification {
	if strings.TrimSpace(claim) == "" {
		return Classification{Type: DefaultType}
	}
	classification, err := llm.Classify[Classification](ctx, c.llm, llm.Request{
		System:    systemPrompt,
		User:      "Affirmation : " + claim,
		MaxTokens: maxTokens,
		Tool:      c.tool,
	})
	if err != nil || !slices.Contains(typeNames, string(classification.Type)) {
		return Classification{Type: DefaultType}
	}
	if classification.Indicator == noIndicator {
		classification.Indicator = ""
	}
	return classification
}
