// Package demoflags keeps the demos' original Go flag spellings working with pflag.
package demoflags

import (
	"slices"
	"strings"

	"github.com/spf13/pflag"
)

// Parse accepts registered long flags with either one or two dashes.
// Leave arguments after -- untouched so they can name files starting with -.
func Parse(fs *pflag.FlagSet, args []string) error {
	args = slices.Clone(args)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		name, _, assigned := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if !strings.HasPrefix(arg, "--") {
			args[i] = "-" + arg
		}
		if !assigned && f.NoOptDefVal == "" {
			i++ // The next argument is a value, even if it starts with a dash.
		}
	}
	return fs.Parse(args)
}
