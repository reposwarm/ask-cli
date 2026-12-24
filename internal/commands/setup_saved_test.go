package commands

import (
	"os"
	"strings"
	"testing"

	"github.com/reposwarm/ask-cli/internal/config"
)

// saveEarlierSetup writes the files an earlier setup, or a hand edit, left behind.
func saveEarlierSetup(t *testing.T, envPath, env string, cfg *config.Config) {
	t.Helper()
	if err := os.WriteFile(envPath, []byte(env), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
}

func wantText(t *testing.T, text, part string) {
	t.Helper()
	if !strings.Contains(text, part) {
		t.Errorf("no %q in:\n%s", part, text)
	}
}

// Docker Compose ends a quoted value at its closing quote. What follows is a comment.
func TestSecondSetupReadsQuotedLines(t *testing.T) {
	const oldHub, hub = "https://gitlab.com/o/old.git", "https://gitlab.com/o/new.git"
	tests := []struct {
		name    string
		line    string // the ARCH_HUB_URL line in askbox.env
		wantHub string // in config.json after; "" means the line is left out
	}{
		{"a quote in the comment", "ARCH_HUB_URL='" + hub + "' # was '" + oldHub + "'", hub},
		{"double quotes", `ARCH_HUB_URL="` + hub + `" # was "` + oldHub + `"`, hub},
		{"a # in the quotes", "ARCH_HUB_URL='" + hub + " #x' # c", hub + " #x"},
		{"a $ in single quotes", "ARCH_HUB_URL='https://gitlab.com/$grp/h.git'", "https://gitlab.com/$grp/h.git"},
		{"no closing quote", "ARCH_HUB_URL='" + hub, ""},
		{"text behind the quotes", "ARCH_HUB_URL='" + hub + "'x", ""},
		{"a variable", "ARCH_HUB_URL=https://gitlab.com/$grp/h.git", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envPath := setupSandbox(t)
			saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER='anthropic' # not 'litellm'\nANTHROPIC_API_KEY=FAKE-KEY\n"+tt.line+"\n",
				&config.Config{ArchHub: &config.ArchHubConfig{URL: oldHub}})

			printed := runSetupCmd(t, "", "--non-interactive", "--provider", "anthropic")

			env := readText(t, envPath)
			wantLine(t, env, "ANTHROPIC_API_KEY=FAKE-KEY")
			hub := ""
			if saved := config.LoadFile().ArchHub; saved != nil {
				hub = saved.URL
			}
			if hub != tt.wantHub {
				t.Errorf("config.json has hub %q, want %q", hub, tt.wantHub)
			}
			if tt.wantHub != "" {
				wantLine(t, env, tt.line) // as it was, so Docker Compose reads the same value
				return
			}
			wantNoText(t, env, "ARCH_HUB_URL")
			wantText(t, printed, "ARCH_HUB_URL (setup cannot read its line)")
		})
	}
}
