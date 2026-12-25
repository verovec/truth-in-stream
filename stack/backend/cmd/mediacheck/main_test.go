package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var referencePath = filepath.Join("..", "..", debate2022)

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunComparesAnalysisWithMedia(t *testing.T) {
	t.Parallel()
	analysis := writeFile(t, "analysis.json", `{"analysis_status": "complete", "speakers": [
		{"label": "A", "name": "Marine Le Pen"},
		{"label": "B", "name": "Emmanuel Macron"}
	], "frames": [
		{"type": "subtitle", "id": "s1", "speaker": "A"},
		{"type": "subtitle", "id": "s2", "speaker": "B"},
		{"type": "claims", "segment_ids": ["s1"], "claims": [{"claim_id": "c1", "text": "Emmanuel Macron a mis en place la taxe carbone."}]},
		{"type": "claims", "segment_ids": ["s2"], "claims": [{"claim_id": "c2", "text": "Marine Le Pen nie le changement climatique."}]},
		{"type": "claim_result", "claim_id": "c1", "verdict": "disputed", "matches": [{"kind": "claim"}]},
		{"type": "claim_result", "claim_id": "c2", "verdict": "disputed", "matches": [{"kind": "evidence"}]}
	]}`)
	manualPairs := writeFile(t, "pairs.json", `{"climatosceptique": "c2"}`)

	var out strings.Builder
	if err := run([]string{"-reference", referencePath, "-analysis", analysis, "-pairs", manualPairs}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"33 statements checked by the media:\n    4 not settled by the media, left out",
		"[taxe-carbone] false, shown as disputed",
		"  cites the curated corpus or one of these outlets",
		"[climatosceptique] true, shown as disputed",
		"  pairing set by hand\n  app: [c2]",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output misses %q:\n%s", want, out.String())
		}
	}
}

func TestRunRejectsBadInput(t *testing.T) {
	t.Parallel()
	unfinished := writeFile(t, "unfinished.json", `{"analysis_status": "analysing"}`)
	for name, tc := range map[string]struct {
		args    []string
		wantErr string
	}{
		"no analysis":         {args: nil, wantErr: "-analysis is required"},
		"missing file":        {args: []string{"-analysis", "missing.json"}, wantErr: "missing.json"},
		"unfinished analysis": {args: []string{"-analysis", unfinished}, wantErr: `status "analysing"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := run(append(tc.args, "-reference", referencePath), &strings.Builder{})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %v, want one saying %q", err, tc.wantErr)
			}
		})
	}
}
