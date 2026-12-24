package commands

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reposwarm/ask-cli/internal/config"
)

// A config.json that cannot be parsed still holds the user's settings.
// `ask setup` must stop and leave the file as it is, not replace it with
// the defaults plus the provider, and must write no other file.
func TestSetupRefusesBrokenConfigFile(t *testing.T) {
	broken := map[string]string{
		"trailing comma": `{"serverUrl":"http://askbox.internal:8082","adapter":"strands","model":"opus","archHub":{"url":"https://github.com/o/hub.git","branch":"release"},}`,
		"empty file":     ``,
	}
	for name, content := range broken {
		t.Run(name, func(t *testing.T) {
			configDir := t.TempDir()
			dataDir := filepath.Join(t.TempDir(), "data")
			t.Setenv("HOME", t.TempDir())
			t.Setenv("ASK_CONFIG_DIR", configDir)
			t.Setenv("ASK_DATA_DIR", dataDir)
			path := filepath.Join(configDir, "config.json")
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}

			rootCmd.SetArgs([]string{"setup", "--non-interactive", "--provider", "anthropic", "--skip-docker"})
			t.Cleanup(func() {
				rootCmd.SetArgs(nil)
				// cobra keeps a flag's value between runs.
				for flag, value := range map[string]string{"non-interactive": "false", "provider": "", "skip-docker": "false"} {
					f := setupCmd.Flags().Lookup(flag)
					f.Value.Set(value)
					f.Changed = false
				}
			})
			if err := rootCmd.Execute(); err == nil {
				t.Error("ask setup returned no error")
			}

			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != content {
				t.Errorf("config.json was rewritten:\n%s\nwant it unchanged:\n%s", after, content)
			}
			if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
				t.Errorf("setup created the data dir %s; want nothing written", dataDir)
			}
		})
	}
}

// setupSandbox gives setup its own home, config and data dirs, with no
// GitHub token and no RepoSwarm install to pick settings up from.
func setupSandbox(t *testing.T) (envPath string) {
	t.Helper()
	dataDir := t.TempDir()
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ASK_CONFIG_DIR", t.TempDir())
	t.Setenv("ASK_DATA_DIR", dataDir)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	return filepath.Join(dataDir, "askbox.env")
}

// runSetupCmd runs `ask setup --skip-docker` with args, typing the lines of
// stdin at its prompts, and returns all it printed.
func runSetupCmd(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	if err := os.WriteFile(in, []byte(stdin), 0600); err != nil {
		t.Fatal(err)
	}
	inFile, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer inFile.Close()
	outFile, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer outFile.Close()

	oldIn, oldOut, oldErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = inFile, outFile, outFile
	rootCmd.SetArgs(append([]string{"setup", "--skip-docker"}, args...))
	err = rootCmd.Execute()
	os.Stdin, os.Stdout, os.Stderr = oldIn, oldOut, oldErr

	// cobra keeps a flag's value between runs.
	rootCmd.SetArgs(nil)
	for _, name := range []string{"non-interactive", "provider", "region", "auth", "model", "proxy-url", "proxy-key", "arch-hub", "github-token", "skip-docker"} {
		f := setupCmd.Flags().Lookup(name)
		f.Value.Set(f.DefValue)
		f.Changed = false
	}
	if err != nil {
		t.Fatalf("ask setup %v: %v", args, err)
	}
	printed, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(printed)
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func wantLine(t *testing.T, text, line string) {
	t.Helper()
	if !slices.Contains(strings.Split(text, "\n"), line) {
		t.Errorf("no line %q in:\n%s", line, text)
	}
}

func wantNoText(t *testing.T, text, part string) {
	t.Helper()
	if strings.Contains(text, part) {
		t.Errorf("unwanted %q in:\n%s", part, text)
	}
}

const testHub = "https://github.com/org/arch-hub.git"

func TestSecondSetupKeepsArchHub(t *testing.T) {
	noFlag := []string{"--non-interactive", "--provider", "bedrock"}

	t.Run("no --arch-hub", func(t *testing.T) {
		envPath := setupSandbox(t)
		runSetupCmd(t, "", append(noFlag, "--arch-hub", testHub, "--github-token", "ghp_FAKE")...)
		printed := runSetupCmd(t, "", noFlag...)
		env := readText(t, envPath)
		wantLine(t, env, "ARCH_HUB_URL="+testHub)
		wantLine(t, env, "GITHUB_TOKEN=ghp_FAKE")
		if !strings.Contains(printed, "Kept the saved arch-hub") || !strings.Contains(printed, "Kept the saved GITHUB_TOKEN") {
			t.Errorf("setup does not say what it kept:\n%s", printed)
		}
		wantNoText(t, printed, "ghp_FAKE")
	})

	t.Run("Enter at the prompt", func(t *testing.T) {
		envPath := setupSandbox(t)
		runSetupCmd(t, "", append(noFlag, "--arch-hub", testHub)...)
		runSetupCmd(t, "\n\n", "--provider", "bedrock", "--region", "us-east-1", "--auth", "iam-role", "--model", "opus")
		wantLine(t, readText(t, envPath), "ARCH_HUB_URL="+testHub)
	})

	// README: a local askbox moves to another hub by an edit of askbox.env.
	t.Run("hub changed in askbox.env", func(t *testing.T) {
		envPath := setupSandbox(t)
		runSetupCmd(t, "", append(noFlag, "--arch-hub", testHub)...)
		moved := "https://github.com/org/moved.git"
		env := strings.ReplaceAll(readText(t, envPath), testHub, moved)
		if err := os.WriteFile(envPath, []byte(env), 0600); err != nil {
			t.Fatal(err)
		}
		runSetupCmd(t, "", noFlag...)
		wantLine(t, readText(t, envPath), "ARCH_HUB_URL="+moved)
		if got := config.LoadFile().ArchHub.URL; got != moved {
			t.Errorf("config.json has hub %q, want %q", got, moved)
		}
	})

	// The state an earlier second setup left behind.
	t.Run("hub only in config.json, with a branch", func(t *testing.T) {
		envPath := setupSandbox(t)
		saved := &config.Config{ArchHub: &config.ArchHubConfig{URL: testHub, Branch: "release"}}
		if err := config.Save(saved); err != nil {
			t.Fatal(err)
		}
		runSetupCmd(t, "", noFlag...)
		wantLine(t, readText(t, envPath), "ARCH_HUB_URL="+testHub)
		if got := config.LoadFile().ArchHub.Branch; got != "release" {
			t.Errorf("config.json has branch %q, want release", got)
		}
	})

	t.Run("a new --arch-hub wins and the old token goes", func(t *testing.T) {
		envPath := setupSandbox(t)
		runSetupCmd(t, "", append(noFlag, "--arch-hub", testHub, "--github-token", "ghp_FAKE")...)
		other := "https://github.com/other/hub.git"
		runSetupCmd(t, "", append(noFlag, "--arch-hub", other)...)
		env := readText(t, envPath)
		wantLine(t, env, "ARCH_HUB_URL="+other)
		wantNoText(t, env, "ghp_FAKE")
	})
}
