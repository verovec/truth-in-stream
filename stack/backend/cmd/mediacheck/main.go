// Command mediacheck compares the verdicts the app gave on a real debate with
// the fact-checks the media published on it. It needs no key, no database and
// no network: it reads a saved analysis. See docs/media-accuracy.md.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/verovec/truth-in-stream/backend/internal/eval"
)

// debate2022 is the reference debate, from the module root where make runs this.
var debate2022 = filepath.Join("internal", "eval", "testdata", "media", "presidentielle-2022.json")

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "mediacheck:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("mediacheck", flag.ContinueOnError)
	analysisPath := flags.String("analysis", "", "saved response of GET /api/videos/{id}/analysis (required)")
	referencePath := flags.String("reference", debate2022, "statements of the debate checked by the media")
	pairsPath := flags.String("pairs", "", `optional JSON object correcting the automatic pairing: {"statement id": "claim id"}, or "" for no claim`)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *analysisPath == "" {
		return errors.New("-analysis is required")
	}

	reference, err := eval.LoadMediaReference(*referencePath)
	if err != nil {
		return err
	}
	claims, err := eval.LoadAppClaims(*analysisPath)
	if err != nil {
		return err
	}
	manualPairs, err := eval.LoadManualPairs(*pairsPath)
	if err != nil {
		return err
	}
	pairs, err := eval.PairStatements(reference, claims, manualPairs)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, eval.FormatMediaReport(reference, pairs, claims))
	return err
}
