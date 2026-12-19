package commands

import (
	"bytes"
	"strings"
	"testing"
)

func TestSetVersionReachesVersionFlag(t *testing.T) {
	old := rootCmd.Version
	t.Cleanup(func() { SetVersion(old) })

	SetVersion("0.2.99")

	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetArgs([]string{"--version"})
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetArgs(nil)
		// cobra keeps a flag's value between runs: without this reset, every
		// later rootCmd.Execute() in this package prints the version and stops.
		if f := rootCmd.Flags().Lookup("version"); f != nil {
			f.Value.Set("false")
			f.Changed = false
		}
	})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("ask --version: %v", err)
	}
	if got := out.String(); !strings.Contains(got, "0.2.99") {
		t.Fatalf("ask --version printed %q, want it to contain 0.2.99", got)
	}
}
