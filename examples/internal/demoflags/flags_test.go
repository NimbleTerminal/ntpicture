package demoflags

import (
	"testing"

	"github.com/spf13/pflag"
)

func TestParsePreservesValuesAndFilenames(t *testing.T) {
	fs := pflag.NewFlagSet("demo", pflag.ContinueOnError)
	mode := fs.String("mode", "", "")
	width := fs.Int("width", 0, "")
	args := []string{"-width=4", "--mode", "-width", "--", "-mode"}
	if err := Parse(fs, args); err != nil {
		t.Fatal(err)
	}
	if *width != 4 || *mode != "-width" || fs.NArg() != 1 || fs.Arg(0) != "-mode" {
		t.Fatalf("width=%d mode=%q args=%q", *width, *mode, fs.Args())
	}
}
