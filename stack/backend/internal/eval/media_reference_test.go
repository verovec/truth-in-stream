package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/verovec/truth-in-stream/backend/internal/verify"
)

const (
	macron = "Emmanuel Macron"
	lePen  = "Marine Le Pen"
)

func loadDebate2022(t *testing.T) MediaReference {
	t.Helper()
	reference, err := LoadMediaReference(filepath.Join("testdata", "media", "presidentielle-2022.json"))
	if err != nil {
		t.Fatal(err)
	}
	return reference
}

func writeJSON(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "content.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertErrorSays(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want one saying %q", err, want)
	}
}

func ratedStatement(id, text string, ratings ...string) MediaStatement {
	statement := MediaStatement{ID: id, Speaker: lePen, Text: text}
	for _, rating := range ratings {
		statement.Checks = append(statement.Checks, PublishedCheck{Outlet: "RTBF", URL: "https://www.rtbf.be/check", Rating: rating})
	}
	return statement
}

func TestDebate2022ExpectedVerdicts(t *testing.T) {
	t.Parallel()
	count := make(map[string]int)
	for _, statement := range loadDebate2022(t).Statements {
		count[statement.expectedVerdict()]++
	}
	want := map[string]int{verify.VerdictCredible: 18, verify.VerdictDisputed: 11, mediaUnsettled: 4}
	if diff := cmp.Diff(want, count); diff != "" {
		t.Errorf("expected verdicts mismatch (-want +got):\n%s", diff)
	}
}

func TestExpectedVerdict(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		ratings []string
		want    string
	}{
		{name: "mostly true is credible", ratings: []string{"plutôt vrai"}, want: verify.VerdictCredible},
		{name: "outlets agree in different words", ratings: []string{"faux", "plutôt faux"}, want: verify.VerdictDisputed},
		{name: "outlets disagree", ratings: []string{"vrai", "faux"}, want: mediaUnsettled},
		{name: "nuanced", ratings: []string{"à nuancer"}, want: mediaUnsettled},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ratedStatement("s", "text", tc.ratings...).expectedVerdict(); got != tc.want {
				t.Errorf("expectedVerdict() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMediaStatementValidateRejects(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		statement MediaStatement
		wantErr   string
	}{
		"unknown rating": {statement: ratedStatement("s", "text", "bof"), wantErr: `unknown rating "bof"`},
		"no check":       {statement: ratedStatement("s", "text"), wantErr: "needs an id"},
		"no text":        {statement: ratedStatement("s", "", "vrai"), wantErr: "needs an id"},
		"no url": {
			statement: MediaStatement{ID: "s", Speaker: lePen, Text: "text", Checks: []PublishedCheck{{Outlet: "RTBF", Rating: "vrai"}}},
			wantErr:   "without an outlet or a valid url",
		},
		"no outlet": {
			statement: MediaStatement{ID: "s", Speaker: lePen, Text: "text", Checks: []PublishedCheck{{URL: "https://www.rtbf.be/1", Rating: "vrai"}}},
			wantErr:   "without an outlet or a valid url",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assertErrorSays(t, tc.statement.validate(), tc.wantErr)
		})
	}
}

func TestLoadMediaReferenceRejects(t *testing.T) {
	t.Parallel()
	const statement = `{"id": "s", "speaker": "A", "text": "text", "checks": [{"outlet": "RTBF", "url": "https://www.rtbf.be/1", "rating": "vrai"}]}`
	for name, tc := range map[string]struct{ content, wantErr string }{
		"no statement": {content: `{"debate": "D", "date": "2022-04-20", "statements": []}`, wantErr: "needs a debate, a date and statements"},
		"no date":      {content: `{"debate": "D", "statements": [` + statement + `]}`, wantErr: "needs a debate, a date and statements"},
		"duplicate id": {content: `{"debate": "D", "date": "2022-04-20", "statements": [` + statement + `,` + statement + `]}`, wantErr: "duplicate media statement"},
		"broken JSON":  {content: `{`, wantErr: "media reference: decode"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := LoadMediaReference(writeJSON(t, tc.content))
			assertErrorSays(t, err, tc.wantErr)
		})
	}
}

func TestOutletDomains(t *testing.T) {
	t.Parallel()
	domains := loadDebate2022(t).outletDomains()
	if diff := cmp.Diff([]string{"rtbf.be", "afp.com"}, domains); diff != "" {
		t.Errorf("domains mismatch (-want +got):\n%s", diff)
	}
}
