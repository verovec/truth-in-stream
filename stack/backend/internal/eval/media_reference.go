package eval

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/verovec/truth-in-stream/backend/internal/verify"
)

// mediaUnsettled stands for the expected verdict of a statement the media
// neither confirmed nor refuted, or on which two outlets disagree. It is never
// scored: no answer of the app would be right or wrong.
const mediaUnsettled = "unsettled"

// verdictByRating reads an outlet's published rating as the verdict the app
// should give. It is stricter than the claimrating table, which reads
// "en partie vrai" as accurate.
var verdictByRating = map[string]string{
	"vrai":                       verify.VerdictCredible,
	"plutôt vrai":                verify.VerdictCredible,
	"faux":                       verify.VerdictDisputed,
	"plutôt faux":                verify.VerdictDisputed,
	"en partie vrai":             mediaUnsettled,
	"à nuancer":                  mediaUnsettled,
	"une question de définition": mediaUnsettled,
	"invérifiable":               mediaUnsettled,
}

// MediaReference is a real debate with the statements the media fact-checked.
type MediaReference struct {
	Debate     string           `json:"debate"`
	Date       string           `json:"date"`
	Statements []MediaStatement `json:"statements"`
}

// MediaStatement is one statement of the debate and every check published on it.
type MediaStatement struct {
	ID      string           `json:"id"`
	Speaker string           `json:"speaker"`
	Text    string           `json:"text"`
	Checks  []PublishedCheck `json:"checks"`
}

// PublishedCheck is one outlet's published fact-check, with its rating verbatim.
type PublishedCheck struct {
	Outlet string `json:"outlet"`
	URL    string `json:"url"`
	Rating string `json:"rating"`
}

// LoadMediaReference reads a reference file and rejects any statement that
// could not be scored.
func LoadMediaReference(path string) (MediaReference, error) {
	var reference MediaReference
	if err := readJSON(path, &reference); err != nil {
		return MediaReference{}, fmt.Errorf("eval: media reference: %w", err)
	}
	if reference.Debate == "" || reference.Date == "" || len(reference.Statements) == 0 {
		return MediaReference{}, fmt.Errorf("eval: media reference %s needs a debate, a date and statements", path)
	}
	seen := make(map[string]bool, len(reference.Statements))
	for _, statement := range reference.Statements {
		if seen[statement.ID] {
			return MediaReference{}, fmt.Errorf("eval: duplicate media statement %q", statement.ID)
		}
		seen[statement.ID] = true
		if err := statement.validate(); err != nil {
			return MediaReference{}, err
		}
	}
	return reference, nil
}

func (s MediaStatement) validate() error {
	if s.ID == "" || s.Speaker == "" || s.Text == "" || len(s.Checks) == 0 {
		return fmt.Errorf("eval: media statement %q needs an id, a speaker, a text and a check", s.ID)
	}
	for _, check := range s.Checks {
		if _, known := verdictByRating[check.Rating]; !known {
			return fmt.Errorf("eval: media statement %q has unknown rating %q", s.ID, check.Rating)
		}
		if check.Outlet == "" || registeredDomain(check.URL) == "" {
			return fmt.Errorf("eval: media statement %q has a check without an outlet or a valid url", s.ID)
		}
	}
	return nil
}

// expectedVerdict is the verdict all the outlets share, or mediaUnsettled.
func (s MediaStatement) expectedVerdict() string {
	expected := verdictByRating[s.Checks[0].Rating]
	for _, check := range s.Checks[1:] {
		if verdictByRating[check.Rating] != expected {
			return mediaUnsettled
		}
	}
	return expected
}

func (r MediaReference) outletDomains() []string {
	var domains []string
	for _, statement := range r.Statements {
		for _, check := range statement.Checks {
			if domain := registeredDomain(check.URL); !slices.Contains(domains, domain) {
				domains = append(domains, domain)
			}
		}
	}
	return domains
}

// registeredDomain is the domain an outlet owns, such as "afp.com" for
// https://factuel.afp.com/doc, or "" when the page has no usable URL.
func registeredDomain(pageURL string) string {
	page, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}
	domain, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(page.Hostname()))
	if err != nil {
		return ""
	}
	return domain
}

func readJSON(path string, target any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}
