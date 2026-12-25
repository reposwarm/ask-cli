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

// runSetupCmd is trySetupCmd for a setup that must work.
func runSetupCmd(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	printed, err := trySetupCmd(t, stdin, args...)
	if err != nil {
		t.Fatalf("ask setup %v: %v", args, err)
	}
	return printed
}

// trySetupCmd runs `ask setup --skip-docker` with args, typing the lines of
// stdin at its prompts, and returns all it printed.
func trySetupCmd(t *testing.T, stdin string, args ...string) (string, error) {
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
	setupErr := rootCmd.Execute()
	os.Stdin, os.Stdout, os.Stderr = oldIn, oldOut, oldErr

	// cobra keeps a flag's value between runs.
	rootCmd.SetArgs(nil)
	for _, name := range []string{"non-interactive", "provider", "region", "auth", "model", "proxy-url", "proxy-key", "arch-hub", "github-token", "port", "skip-docker", "for-agent", "json"} {
		f := setupCmd.Flag(name)
		f.Value.Set(f.DefValue)
		f.Changed = false
	}
	printed, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(printed), setupErr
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
		if hub := config.LoadFile().ArchHub; hub != nil {
			t.Errorf("config.json still has hub %q", hub.URL)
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

// A second setup starts from a hand-edited askbox.env and a config.json.
func TestSecondSetupHubAndTokenEdges(t *testing.T) {
	const gitlab = "https://gitlab.com/o/hub.git"
	tests := []struct {
		name      string
		env       string // askbox.env before
		configHub string
		ghToken   string // GH_TOKEN in the shell
		args      []string
		want      []string
		gone      string // must not be in askbox.env after
		wantHub   string // in config.json after
	}{
		{name: "GH_TOKEN is for github.com hubs only", ghToken: "SHELL-TOKEN",
			env: "ARCH_HUB_URL=" + gitlab + "\nGITHUB_TOKEN=SAVED\n", configHub: gitlab,
			want: []string{"ARCH_HUB_URL=" + gitlab, "GITHUB_TOKEN=SAVED"}, wantHub: gitlab},
		{name: "GH_TOKEN beats the saved token of a github.com hub", ghToken: "SHELL-TOKEN",
			env: "ARCH_HUB_URL=" + testHub + "\nGITHUB_TOKEN=SAVED\n", configHub: testHub,
			want: []string{"GITHUB_TOKEN=SHELL-TOKEN"}, wantHub: testHub},
		{name: "a token saved with no hub does not go to the hub of config.json",
			env: "GITHUB_TOKEN=SAVED\n", configHub: testHub,
			want: []string{"ARCH_HUB_URL=" + testHub}, gone: "SAVED", wantHub: testHub},
		{name: "an empty --arch-hub drops the hub and its token",
			env: "ARCH_HUB_URL=" + testHub + "\nGITHUB_TOKEN=SAVED\n", configHub: testHub,
			args: []string{"--arch-hub", ""}, gone: "ARCH_HUB_URL"},
		{name: "an empty --arch-hub drops a token saved with no hub",
			env: "GITHUB_TOKEN=SAVED\n", configHub: testHub,
			args: []string{"--arch-hub", ""}, gone: "SAVED"},
		{name: "neither are quotes with a comment behind them",
			env: "ARCH_HUB_URL='" + gitlab + "' # moved\n", configHub: testHub,
			want: []string{"ARCH_HUB_URL='" + gitlab + "' # moved"}},
		{name: "a comment is not part of the hub",
			env: "ARCH_HUB_URL=" + gitlab + " # moved\n", configHub: testHub,
			want: []string{"ARCH_HUB_URL=" + gitlab + " # moved"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envPath := setupSandbox(t)
			t.Setenv("GH_TOKEN", tt.ghToken)
			if err := os.WriteFile(envPath, []byte(tt.env), 0600); err != nil {
				t.Fatal(err)
			}
			if err := config.Save(&config.Config{ArchHub: &config.ArchHubConfig{URL: tt.configHub}}); err != nil {
				t.Fatal(err)
			}

			runSetupCmd(t, "", append([]string{"--non-interactive", "--provider", "anthropic"}, tt.args...)...)

			env := readText(t, envPath)
			for _, line := range tt.want {
				wantLine(t, env, line)
			}
			if tt.gone != "" {
				wantNoText(t, env, tt.gone)
			}
			hub := ""
			if saved := config.LoadFile().ArchHub; saved != nil {
				hub = saved.URL
			}
			if hub != tt.wantHub {
				t.Errorf("config.json has hub %q, want %q", hub, tt.wantHub)
			}
		})
	}
}

func TestSecondSetupKeepsProviderKey(t *testing.T) {
	const (
		anthropic = "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=FAKE-KEY\n"
		litellm   = "CLAUDE_PROVIDER=litellm\nANTHROPIC_BASE_URL=http://proxy:4000\nLITELLM_API_KEY=FAKE-KEY\n"
		awsKeys   = "CLAUDE_PROVIDER=bedrock\nAWS_ACCESS_KEY_ID=FAKE-ID\nAWS_SECRET_ACCESS_KEY=FAKE-KEY\n"
		awsBearer = "CLAUDE_PROVIDER=bedrock\nAWS_BEARER_TOKEN_BEDROCK=FAKE-KEY\n"
	)
	tests := []struct {
		name  string
		env   string // askbox.env before
		auth  string // authMethod in config.json before
		args  []string
		stdin string
		want  []string // lines of askbox.env after
		kept  string   // what setup says it kept; "" means the saved key must be gone
	}{
		{name: "anthropic, no prompt", env: anthropic,
			args: []string{"--non-interactive", "--provider", "anthropic", "--model", "opus"},
			want: []string{"ANTHROPIC_API_KEY=FAKE-KEY"}, kept: "Kept the saved ANTHROPIC_API_KEY"},
		// Docker Compose reads $cd as a variable when the quotes are lost.
		{name: "anthropic, key in quotes", env: "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY='FAKE$cd #1'\n",
			args: []string{"--non-interactive", "--provider", "anthropic"},
			want: []string{"ANTHROPIC_API_KEY='FAKE$cd #1'"}, kept: "Kept the saved ANTHROPIC_API_KEY"},
		{name: "anthropic, empty quotes are no key", env: "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=\"\" # none\n",
			args: []string{"--non-interactive", "--provider", "anthropic"}},
		{name: "anthropic, agent mode", env: anthropic,
			args: []string{"--for-agent", "--provider", "anthropic"},
			want: []string{"ANTHROPIC_API_KEY=FAKE-KEY"}, kept: "Kept the saved ANTHROPIC_API_KEY"},
		{name: "anthropic, Enter at the prompt", env: anthropic,
			args: []string{"--provider", "anthropic", "--model", "opus"}, stdin: "\n\n",
			want: []string{"ANTHROPIC_API_KEY=FAKE-KEY"}, kept: "Kept the saved ANTHROPIC_API_KEY"},
		{name: "anthropic, new key typed", env: anthropic,
			args: []string{"--provider", "anthropic", "--model", "opus"}, stdin: "NEW\n\n",
			want: []string{"ANTHROPIC_API_KEY=NEW"}},
		{name: "another provider", env: anthropic,
			args: []string{"--non-interactive", "--provider", "litellm", "--proxy-url", "http://proxy:4000"}},

		{name: "litellm, no flags", env: litellm,
			args: []string{"--non-interactive", "--provider", "litellm"},
			want: []string{"LITELLM_API_KEY=FAKE-KEY", "ANTHROPIC_BASE_URL=http://proxy:4000"}, kept: "Kept the saved LITELLM_API_KEY"},
		{name: "litellm, Enter at both prompts", env: litellm,
			args: []string{"--provider", "litellm", "--model", "opus"}, stdin: "\n\n\n",
			want: []string{"LITELLM_API_KEY=FAKE-KEY", "ANTHROPIC_BASE_URL=http://proxy:4000"}, kept: "Kept the saved LITELLM_API_KEY"},
		{name: "litellm, another proxy", env: litellm,
			args: []string{"--non-interactive", "--provider", "litellm", "--proxy-url", "http://other:4000"},
			want: []string{"ANTHROPIC_BASE_URL=http://other:4000"}},

		{name: "bedrock access keys, no --auth", env: awsKeys, auth: "access-keys",
			args: []string{"--non-interactive", "--provider", "bedrock"},
			want: []string{"AWS_ACCESS_KEY_ID=FAKE-ID", "AWS_SECRET_ACCESS_KEY=FAKE-KEY"}, kept: "Kept the saved AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY"},
		{name: "bedrock access keys, Enter at every prompt", env: awsKeys, auth: "access-keys",
			args: []string{"--provider", "bedrock"}, stdin: "\n\n\n\n\n\n",
			want: []string{"AWS_ACCESS_KEY_ID=FAKE-ID", "AWS_SECRET_ACCESS_KEY=FAKE-KEY"}, kept: "Kept the saved AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY"},
		{name: "bedrock access keys, new pair typed", env: awsKeys, auth: "access-keys",
			args: []string{"--provider", "bedrock", "--region", "us-east-1", "--model", "opus"}, stdin: "\nNEW-ID\nNEW-SECRET\n\n",
			want: []string{"AWS_ACCESS_KEY_ID=NEW-ID", "AWS_SECRET_ACCESS_KEY=NEW-SECRET"}},
		{name: "bedrock API key", env: awsBearer, auth: "api-keys",
			args: []string{"--non-interactive", "--provider", "bedrock", "--auth", "api-keys"},
			want: []string{"AWS_BEARER_TOKEN_BEDROCK=FAKE-KEY"}, kept: "Kept the saved AWS_BEARER_TOKEN_BEDROCK"},
		{name: "bedrock profile", env: "CLAUDE_PROVIDER=bedrock\nAWS_PROFILE=team\n", auth: "profile",
			args: []string{"--non-interactive", "--provider", "bedrock"},
			want: []string{"AWS_PROFILE=team"}, kept: "Kept the saved AWS_PROFILE"},
		{name: "bedrock, now with a role", env: awsKeys, auth: "access-keys",
			args: []string{"--non-interactive", "--provider", "bedrock", "--auth", "iam-role"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envPath := setupSandbox(t)
			if err := os.WriteFile(envPath, []byte(tt.env), 0600); err != nil {
				t.Fatal(err)
			}
			provider, _, _ := strings.Cut(strings.TrimPrefix(tt.env, "CLAUDE_PROVIDER="), "\n")
			saved := &config.Config{Provider: &config.ProviderConfig{Name: provider, AuthMethod: tt.auth}}
			if err := config.Save(saved); err != nil {
				t.Fatal(err)
			}

			printed := runSetupCmd(t, tt.stdin, tt.args...)

			env := readText(t, envPath)
			for _, line := range tt.want {
				wantLine(t, env, line)
			}
			if tt.kept == "" {
				wantNoText(t, env, "FAKE")
				wantNoText(t, printed, "Kept the saved")
			} else if !strings.Contains(printed, tt.kept) {
				t.Errorf("setup does not say %q:\n%s", tt.kept, printed)
			}
			wantNoText(t, printed, "FAKE")
			info, err := os.Stat(envPath)
			if err != nil {
				t.Fatal(err)
			}
			if mode := info.Mode().Perm(); mode != 0600 {
				t.Errorf("askbox.env has mode %o, want 600", mode)
			}
		})
	}
}

func TestSetupRefusesUnknownNames(t *testing.T) {
	tests := []struct {
		args []string
		want string // the names the error lists
	}{
		{[]string{"--provider", "bedrok"}, "anthropic, bedrock, litellm"},
		{[]string{"--provider", "bedrock", "--auth", "access_keys"}, "iam-role, access-keys, profile, api-keys"},
		{[]string{"--auth", "access_keys"}, "iam-role, access-keys, profile, api-keys"},
	}
	for _, tt := range tests {
		for _, mode := range []string{"--non-interactive=true", "--non-interactive=false"} {
			t.Run(strings.Join(append(tt.args, mode), " "), func(t *testing.T) {
				envPath := setupSandbox(t)
				runSetupCmd(t, "", "--non-interactive", "--provider", "bedrock", "--auth", "iam-role", "--model", "opus")
				env, cfg := readText(t, envPath), readText(t, config.Path())

				printed, err := trySetupCmd(t, "\n\n\n\n\n\n", append(tt.args, mode)...)

				if err == nil {
					t.Fatal("ask setup returned no error")
				}
				wantText(t, err.Error(), tt.want)
				wantNoText(t, printed, "[1/2/3]") // no question before the error
				if readText(t, envPath) != env || readText(t, config.Path()) != cfg {
					t.Error("setup changed a saved file")
				}
			})
		}
	}
}

func TestSetupTakesEveryNameInItsHelp(t *testing.T) {
	setupSandbox(t)
	for _, provider := range []string{"anthropic", "bedrock", "litellm"} {
		for _, auth := range []string{"", "iam-role", "access-keys", "profile", "api-keys"} {
			runSetupCmd(t, "", "--non-interactive", "--provider", provider, "--auth", auth)
			saved := config.LoadFile().Provider
			if saved.Name != provider || (auth != "" && saved.AuthMethod != auth) {
				t.Errorf("--provider %s --auth %q saved %+v", provider, auth, *saved)
			}
		}
	}
}

// A setup that reuses a RepoSwarm config saves names that --provider and --auth take.
func TestSetupTakesTheNamesOfAReusedConfig(t *testing.T) {
	const bedrock = "CLAUDE_CODE_USE_BEDROCK=1\nAWS_REGION=us-east-1\n"
	for name, workerEnv := range map[string]string{
		"anthropic":   "ANTHROPIC_API_KEY=FAKE\n",
		"litellm":     "ANTHROPIC_BASE_URL=http://proxy:4000\n",
		"iam-role":    bedrock,
		"access-keys": bedrock + "AWS_ACCESS_KEY_ID=FAKE\nAWS_SECRET_ACCESS_KEY=FAKE\n",
		"profile":     bedrock + "AWS_PROFILE=team\n",
		"api-keys":    bedrock + "AWS_BEARER_TOKEN_BEDROCK=FAKE\n",
	} {
		t.Run(name, func(t *testing.T) {
			setupSandbox(t)
			dir := filepath.Join(".reposwarm", "temporal")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "worker.env"), []byte(workerEnv), 0600); err != nil {
				t.Fatal(err)
			}
			runSetupCmd(t, "y\n\n\n\n\n\n\n")
			saved := config.LoadFile().Provider
			if saved.Name != name && saved.AuthMethod != name {
				t.Fatalf("setup saved %+v, want %s", *saved, name)
			}
			runSetupCmd(t, "", "--non-interactive", "--provider", saved.Name, "--auth", saved.AuthMethod)
		})
	}
}
