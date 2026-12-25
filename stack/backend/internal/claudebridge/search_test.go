package claudebridge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const statement = "En 2022, 10 % des obligations de quitter le territoire sont exécutées."

// threePages is a Claude that finds pages a, b and c.
const threePages = `
echo '{"type":"user","message":"[{\\"url\\":\\"'$SITE'/a\\"},{\\"url\\":\\"'$SITE'/b\\"},{\\"url\\":\\"'$SITE'/c\\"}]"}'
echo '{"type":"result","structured_output":{"pages":[{"title":"A","url":"'$SITE'/a","excerpt":"a"},{"title":"B","url":"'$SITE'/b","excerpt":"b"},{"title":"C","url":"'$SITE'/c","excerpt":"c"}]}}'
`

// newFakeSearch returns a WebSearch whose Claude is a shell script and whose web is
// site. The script may use $SITE, the address of site.
func newFakeSearch(t *testing.T, site http.Handler, script string) (search *WebSearch, siteURL, workDir string) {
	t.Helper()
	server := httptest.NewServer(site)
	t.Cleanup(server.Close)
	claude, workDir := newFakeClaude(t, "SITE="+server.URL+"\n"+script)
	return &WebSearch{claude: claude, browser: server.Client(), timeout: SearchTimeout}, server.URL, workDir
}

func servePage(content string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(content))
	})
}

func TestSearchQuotesTheRealPages(t *testing.T) {
	const paragraph = "En 2022, environ 10 % des obligations de quitter le territoire français ont été exécutées."
	search, siteURL, workDir := newFakeSearch(t, servePage("<p>"+paragraph+"</p>"), `
cat > stdin.txt
printf '%s\n' "$@" > arguments.txt
echo '{"type":"user","message":{"content":[{"type":"tool_result","content":"Links: [{\\"url\\":\\"'$SITE'/bilan\\"}]"}]}}'
echo '{"type":"result","structured_output":{"pages":[
{"title":"Bilan","url":"'$SITE'/bilan","excerpt":"court"},
{"title":"Accueil","url":"'$SITE'/","excerpt":"court"},
{"title":"Inventée","url":"'$SITE'/invented","excerpt":"court"}]}}' | tr -d '\n'
`)

	pages, err := search.Search(t.Context(), statement, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].URL != siteURL+"/bilan" {
		t.Fatalf("pages = %+v, want only the page the search returned", pages)
	}
	if !slices.Equal(pages[0].Passages, []string{paragraph}) {
		t.Errorf("passages = %q, want the page's paragraph", pages[0].Passages)
	}
	// The label keeps a statement starting with "/" from reading like a CLI command.
	if got := readFile(t, workDir, "stdin.txt"); got != "Statement: "+statement {
		t.Errorf("Claude was asked %q, want the statement after a label", got)
	}
	if arguments := readFile(t, workDir, "arguments.txt"); !strings.Contains(arguments, "return the first 6 pages") {
		t.Errorf("arguments = %s, want twice as many pages asked for", arguments)
	}
}

func TestSearchListsEachPageOfItsTwoSearchesOnce(t *testing.T) {
	search, siteURL, _ := newFakeSearch(t, http.NotFoundHandler(), `
echo '{"type":"user","message":"[{\\"url\\":\\"'$SITE'/a\\"}]"}'
echo '{"type":"user","message":"[{\\"url\\":\\"'$SITE'/b\\"}]"}'
echo '{"type":"result","structured_output":{"pages":[{"title":"A","url":"'$SITE'/a","excerpt":"a"},{"title":"A","url":"'$SITE'/a","excerpt":"a"},{"title":"B","url":"'$SITE'/b","excerpt":"b"}]}}'
`)

	pages, err := search.Search(t.Context(), statement, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || pages[0].URL != siteURL+"/a" || pages[1].URL != siteURL+"/b" {
		t.Errorf("pages = %+v, want A then B", pages)
	}
}

func TestSearchPausesWithThePlan(t *testing.T) {
	search, _, _ := newFakeSearch(t, http.NotFoundHandler(), threePages)
	search.claude.plan.blockedUntil = time.Now().Add(time.Hour)

	if _, err := search.Search(t.Context(), statement, 1); !errors.Is(err, ErrPlanLimit) {
		t.Errorf("error = %v, want ErrPlanLimit", err)
	}
}

func TestSearchKeepsTheExcerptOfAPageItCannotRead(t *testing.T) {
	search, _, _ := newFakeSearch(t, http.NotFoundHandler(), `
echo '{"type":"user","message":"[{\\"url\\":\\"'$SITE'/a\\"},{\\"url\\":\\"'$SITE'/b\\"}]"}'
echo '{"type":"result","structured_output":{"pages":[{"title":"A","url":"'$SITE'/a","excerpt":"cité"},{"title":"B","url":"'$SITE'/b","excerpt":""}]}}'
`)

	pages, err := search.Search(t.Context(), statement, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].Excerpt != "cité" || len(pages[0].Passages) != 0 {
		t.Errorf("pages = %+v, want A with its excerpt and not B, which has nothing to quote", pages)
	}
}

func TestSearchKeepsTheExcerptOfAPageThatDoesNotMentionTheStatement(t *testing.T) {
	page := servePage("<p>Cet article est réservé à nos abonnés, connectez-vous ou abonnez-vous pour le lire.</p>")
	search, _, _ := newFakeSearch(t, page, threePages)

	pages, err := search.Search(t.Context(), statement, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].Excerpt != "a" || len(pages[0].Passages) != 0 {
		t.Errorf("pages = %+v, want one page with its excerpt", pages)
	}
}

func TestSearchStopsOnceItHasEnoughPages(t *testing.T) {
	tests := []struct{ asked, wantPages int }{
		{asked: 5, wantPages: enoughPages},
		{asked: 2, wantPages: 2},
	}
	for _, tt := range tests {
		search, _, workDir := newFakeSearch(t, http.NotFoundHandler(), "echo run >> runs.txt\n"+threePages)
		pages, err := search.Search(t.Context(), statement, tt.asked)
		if err != nil {
			t.Fatal(err)
		}
		if len(pages) != tt.wantPages {
			t.Errorf("%d pages for %d asked, want %d", len(pages), tt.asked, tt.wantPages)
		}
		if runs := strings.Count(readFile(t, workDir, "runs.txt"), "run"); runs != 1 {
			t.Errorf("%d searches for %d pages, want 1", runs, tt.asked)
		}
	}
}

func TestSearchStopsWhenItTakesTooLong(t *testing.T) {
	search, _, _ := newFakeSearch(t, http.NotFoundHandler(), "exec sleep 30")
	search.timeout = 50 * time.Millisecond

	if _, err := search.Search(t.Context(), statement, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want the deadline", err)
	}
}

func TestSearchRunsWhileEveryAnswerSlotIsTaken(t *testing.T) {
	search, _, _ := newFakeSearch(t, http.NotFoundHandler(), threePages)
	for range maxParallelAnswers {
		search.claude.answerSlots <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	if _, err := search.Search(ctx, statement, 1); err != nil {
		t.Error(err)
	}
}

func TestNewWebSearchDoesNotReadThisMachine(t *testing.T) {
	const secret = "En 2022, 10 % des obligations de quitter le territoire sont un secret de cette machine."
	search, _, _ := newFakeSearch(t, servePage("<p>"+secret+"</p>"), threePages)

	pages, err := NewWebSearch(search.claude).Search(t.Context(), statement, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || len(pages[0].Passages) != 0 {
		t.Errorf("pages = %+v, want nothing read from this machine", pages)
	}
}

func TestSearchTriesAgainWhenTooFewPagesAreFound(t *testing.T) {
	tests := []struct {
		name      string
		later     string
		wantPages int
		wantRuns  int
	}{
		{
			name:      "the next search finds enough",
			later:     `{"type":"result","structured_output":{"pages":[{"title":"A","url":"'$SITE'/a","excerpt":"a"},{"title":"B","url":"'$SITE'/b","excerpt":"b"}]}}`,
			wantPages: 2,
			wantRuns:  2,
		},
		{
			name:      "the next search fails",
			later:     `{"type":"result","is_error":true,"result":"overloaded"}`,
			wantPages: 1,
			wantRuns:  2,
		},
		{
			name:      "the next searches find nothing",
			later:     `{"type":"result","structured_output":{"pages":[]}}`,
			wantPages: 1,
			wantRuns:  maxSearchAttempts,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			search, _, workDir := newFakeSearch(t, http.NotFoundHandler(), `
echo run >> runs.txt
echo '{"type":"user","message":"[{\\"url\\":\\"'$SITE'/a\\"},{\\"url\\":\\"'$SITE'/b\\"}]"}'
if [ "$(wc -l < runs.txt)" -eq 1 ]; then
  echo '{"type":"result","structured_output":{"pages":[{"title":"A","url":"'$SITE'/a","excerpt":"a"}]}}'
else
  echo '`+tt.later+`'
fi
`)
			pages, err := search.Search(t.Context(), statement, 2)
			if err != nil {
				t.Fatal(err)
			}
			if len(pages) != tt.wantPages {
				t.Errorf("%d pages, want %d", len(pages), tt.wantPages)
			}
			if runs := strings.Count(readFile(t, workDir, "runs.txt"), "run"); runs != tt.wantRuns {
				t.Errorf("%d searches, want %d", runs, tt.wantRuns)
			}
		})
	}
}

func TestSearchReportsAFailedFirstSearch(t *testing.T) {
	search, _, _ := newFakeSearch(t, http.NotFoundHandler(), `echo '{"type":"result","is_error":true,"result":"Not logged in"}'`)
	if _, err := search.Search(t.Context(), statement, 5); err == nil || !strings.Contains(err.Error(), "Not logged in") {
		t.Errorf("error = %v, want Claude's message", err)
	}
}
