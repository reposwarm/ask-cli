package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reposwarm/ask-cli/internal/config"
	"github.com/reposwarm/ask-cli/internal/output"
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
		name      string
		line      string // the ARCH_HUB_URL line in askbox.env
		configHub string // before
		wantHub   string // in config.json after; "" means the line is left out
	}{
		{"a quote in the comment", "ARCH_HUB_URL='" + hub + "' # was '" + oldHub + "'", hub, hub},
		{"double quotes", `ARCH_HUB_URL="` + hub + `" # was "` + oldHub + `"`, hub, hub},
		{"a # in the quotes", "ARCH_HUB_URL='" + hub + " #x' # c", hub + " #x", hub + " #x"},
		{"a $ in single quotes", "ARCH_HUB_URL='https://gitlab.com/$grp/h.git'", "https://gitlab.com/$grp/h.git", "https://gitlab.com/$grp/h.git"},
		{"a variable", "ARCH_HUB_URL=https://gitlab.com/$grp/h.git", oldHub, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envPath := setupSandbox(t)
			saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER='anthropic' # not 'litellm'\nANTHROPIC_API_KEY=FAKE-KEY\n"+tt.line+"\n",
				&config.Config{ArchHub: &config.ArchHubConfig{URL: tt.configHub}})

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
			wantText(t, printed, "ARCH_HUB_URL (setup cannot read it for certain)")
		})
	}
}

// askbox.env has mode 0600, config.json 0644. No value may move to the looser file.
func TestSecondSetupCopiesNothingToConfig(t *testing.T) {
	hubs := map[string]string{
		"user and password":        "https://x:HUBSECRET@github.com/o/hub2.git",
		"token in the path":        "https://git.corp/HUBSECRET/hub2.git",
		"two lines run together":   "https://github.com/o/a.gitGITHUB_TOKEN=HUBSECRET",
		"two settings on one line": "https://github.com/o/a.git GITHUB_TOKEN=HUBSECRET",
	}
	for name, hub := range hubs {
		for _, mode := range []string{"--non-interactive", "--for-agent"} {
			t.Run(name+" "+mode, func(t *testing.T) {
				envPath := setupSandbox(t)
				const proxy = "http://u:PROXYSECRET@p:4000"
				saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER=litellm\nANTHROPIC_BASE_URL="+proxy+"\nLITELLM_API_KEY=KEYSECRET\nARCH_HUB_URL="+hub+"\n",
					&config.Config{
						Provider: &config.ProviderConfig{Name: "litellm", ProxyURL: "http://p:4000"},
						ArchHub:  &config.ArchHubConfig{URL: testHub},
					})

				printed := runSetupCmd(t, "", mode, "--provider", "litellm")

				env := readText(t, envPath)
				wantLine(t, env, "ARCH_HUB_URL="+hub)
				wantLine(t, env, "ANTHROPIC_BASE_URL="+proxy)
				wantLine(t, env, "LITELLM_API_KEY=KEYSECRET")
				wantNoText(t, readText(t, config.Path()), "SECRET")
				wantNoText(t, readText(t, config.Path()), testHub) // askbox does not use it any more
				wantNoText(t, printed, "SECRET")
				wantText(t, printed, "ARCH_HUB_URL stays in askbox.env only")
				wantText(t, printed, "ANTHROPIC_BASE_URL stays in askbox.env only")
			})
		}
	}

	t.Run("a saved AWS profile is not shown", func(t *testing.T) {
		envPath := setupSandbox(t)
		const line = "AWS_PROFILE=team AWS_SECRET_ACCESS_KEY=FAKESECRET"
		saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER=bedrock\n"+line+"\n", &config.Config{})
		printed := runSetupCmd(t, "", "--provider", "bedrock", "--auth", "profile")
		wantLine(t, readText(t, envPath), line)
		wantNoText(t, printed, "SECRET")
	})
}

func TestSecondSetupAsksForGitHubToken(t *testing.T) {
	tests := []struct {
		name, hub, typed, want string
	}{
		{"new token typed", testHub, "NEWTOKEN", "GITHUB_TOKEN=NEWTOKEN"},
		{"Enter keeps the saved one", testHub, "", "GITHUB_TOKEN=OLDTOKEN"},
		{"new token typed, hub not on github.com", "https://gitlab.com/o/hub.git", "NEWTOKEN", "GITHUB_TOKEN=NEWTOKEN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envPath := setupSandbox(t)
			saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER=anthropic\nARCH_HUB_URL="+tt.hub+"\nGITHUB_TOKEN=OLDTOKEN\n", &config.Config{})

			printed := runSetupCmd(t, "KEY\nopus\n"+tt.hub+"\n"+tt.typed+"\n", "--provider", "anthropic")

			wantLine(t, readText(t, envPath), tt.want)
			wantText(t, printed, "GitHub Token (Enter keeps the saved one)")
			wantNoText(t, printed, "OLDTOKEN")
		})
	}
}

// A key goes only to the address it was saved with. Setup keeps an address for litellm only.
func TestSecondSetupDropsKeyWithoutItsAddress(t *testing.T) {
	tests := []struct {
		name string
		env  string
		auth string
		args []string
		want []string // names setup says it dropped
	}{
		{"anthropic behind a gateway", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_BASE_URL=http://gw.corp:8080\nANTHROPIC_API_KEY=FAKE\n", "",
			[]string{"--provider", "anthropic"}, []string{"ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL"}},
		{"bedrock behind a gateway", "CLAUDE_PROVIDER=bedrock\nANTHROPIC_BEDROCK_BASE_URL=http://gw.corp:8080\nAWS_BEARER_TOKEN_BEDROCK=FAKE\n", "api-keys",
			[]string{"--provider", "bedrock"}, []string{"ANTHROPIC_BEDROCK_BASE_URL", "AWS_BEARER_TOKEN_BEDROCK"}},
		{"litellm, proxy line not readable", "CLAUDE_PROVIDER=litellm\nANTHROPIC_BASE_URL=http://$p:4000\nLITELLM_API_KEY=FAKE\n", "",
			[]string{"--provider", "litellm"}, []string{"ANTHROPIC_BASE_URL (setup cannot read it for certain)", "LITELLM_API_KEY"}},
		{"litellm, another proxy", "CLAUDE_PROVIDER=litellm\nANTHROPIC_BASE_URL=http://p:4000\nLITELLM_API_KEY=FAKE\n", "",
			[]string{"--provider", "litellm", "--proxy-url", "http://other:4000"}, []string{"LITELLM_API_KEY"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envPath := setupSandbox(t)
			provider := tt.args[1]
			saveEarlierSetup(t, envPath, tt.env, &config.Config{Provider: &config.ProviderConfig{Name: provider, AuthMethod: tt.auth}})

			printed := runSetupCmd(t, "", append([]string{"--non-interactive"}, tt.args...)...)

			wantNoText(t, readText(t, envPath), "FAKE")
			wantNoText(t, printed, "FAKE")
			wantText(t, printed, "Not kept from the old askbox.env: "+strings.Join(tt.want, ", "))
		})
	}
}

// What setup does not keep is lost with the old file, so it must say so.
func TestSecondSetupNamesWhatItDrops(t *testing.T) {
	awsPair := "CLAUDE_PROVIDER=bedrock\nAWS_ACCESS_KEY_ID=FAKE-ID\nAWS_SECRET_ACCESS_KEY=FAKE-KEY\n"
	tests := []struct {
		name string
		env  string
		args []string
		want string
	}{
		{"AWS pair with no config.json", awsPair, []string{"--provider", "bedrock"},
			"AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY"},
		{"lines added by hand", "CLAUDE_PROVIDER=anthropic\nARCH_HUB_ALLOWED_URLS=x\n", []string{"--provider", "anthropic"},
			"ARCH_HUB_ALLOWED_URLS"},
		// The text may be part of a secret, so setup gives the line number only.
		{"a line with no name", "CLAUDE_PROVIDER=anthropic\nFAKEKEY\nfakeKey==\n", []string{"--provider", "anthropic"},
			"line 2 (setup cannot read it for certain), line 3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envPath := setupSandbox(t)
			if err := os.WriteFile(envPath, []byte(tt.env), 0600); err != nil {
				t.Fatal(err)
			}
			printed := runSetupCmd(t, "", append([]string{"--non-interactive"}, tt.args...)...)
			wantText(t, printed, "Not kept from the old askbox.env: "+tt.want+"\n")
			wantNoText(t, strings.ToUpper(printed), "FAKE")
			wantNoText(t, readText(t, envPath), "FAKE")
		})
	}

	t.Run("an unreadable line that a prompt default replaces", func(t *testing.T) {
		envPath := setupSandbox(t)
		saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER=litellm\nANTHROPIC_BASE_URL=http://p:4000/$team\n", &config.Config{})
		printed := runSetupCmd(t, "\n\n\n\n", "--provider", "litellm")
		wantText(t, printed, "Not kept from the old askbox.env: ANTHROPIC_BASE_URL (setup cannot read it for certain)")
	})

	t.Run("a key that starts with #", func(t *testing.T) {
		envPath := setupSandbox(t)
		saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=#abc\n", &config.Config{})
		printed := runSetupCmd(t, "", "--non-interactive", "--provider", "anthropic")
		wantText(t, printed, "Not kept from the old askbox.env: ANTHROPIC_API_KEY (setup cannot read it for certain)")
	})

	t.Run("a comment is no key", func(t *testing.T) {
		envPath := setupSandbox(t)
		saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=# put key\n", &config.Config{})
		printed := runSetupCmd(t, "", "--non-interactive", "--provider", "anthropic")
		wantNoText(t, readText(t, envPath), "ANTHROPIC_API_KEY")
		wantNoText(t, printed, "ANTHROPIC_API_KEY")
	})

	t.Run("temporary AWS keys stay whole", func(t *testing.T) {
		envPath := setupSandbox(t)
		saveEarlierSetup(t, envPath, awsPair+"AWS_SESSION_TOKEN=FAKE-SESSION\n",
			&config.Config{Provider: &config.ProviderConfig{Name: "bedrock", AuthMethod: "access-keys"}})
		runSetupCmd(t, "", "--non-interactive", "--provider", "bedrock")
		wantLine(t, readText(t, envPath), "AWS_SESSION_TOKEN=FAKE-SESSION")
	})

	t.Run("an empty session token is none", func(t *testing.T) {
		envPath := setupSandbox(t)
		saveEarlierSetup(t, envPath, awsPair+"AWS_SESSION_TOKEN=\n",
			&config.Config{Provider: &config.ProviderConfig{Name: "bedrock", AuthMethod: "access-keys"}})
		runSetupCmd(t, "", "--non-interactive", "--provider", "bedrock")
		wantLine(t, readText(t, envPath), "AWS_SECRET_ACCESS_KEY=FAKE-KEY")
	})
}

// One line that setup misreads could name another provider, address or hub.
func TestSecondSetupWithOddLines(t *testing.T) {
	const hubA, hubB = "https://gitlab.com/o/a.git", "https://gitlab.com/o/b.git"
	tests := []struct {
		name string
		env  string
		want []string // lines of askbox.env after
		gone []string
	}{
		{"address with a colon", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_BASE_URL: http://gw:1\nANTHROPIC_API_KEY=FAKE\n",
			nil, []string{"FAKE"}},
		{"address behind a byte order mark", "\ufeffANTHROPIC_BASE_URL=http://gw:1\nCLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=FAKE\n",
			nil, []string{"FAKE"}},
		{"address taken from the shell", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_BASE_URL\nANTHROPIC_API_KEY=FAKE\n",
			nil, []string{"FAKE"}},
		{"second hub line with a colon", "ARCH_HUB_URL=" + hubA + "\nARCH_HUB_URL: " + hubB + "\nGITHUB_TOKEN=TOKB\n",
			[]string{"ARCH_HUB_URL=" + hubB, "GITHUB_TOKEN=TOKB"}, []string{hubA}},
		{"settings inside a quote over many lines", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=FAKE\nARCH_HUB_URL=" + hubA + "\nGITHUB_TOKEN=TOKA\nNOTE='old\nARCH_HUB_URL=" + hubB + "\n'\n",
			nil, []string{hubA, hubB, "TOKA", "FAKE"}},
		{"the same, with an escaped quote", "CLAUDE_PROVIDER=anthropic\nARCH_HUB_URL=" + hubA + "\nGITHUB_TOKEN=TOKA\nNOTE='it\\'s old\nARCH_HUB_URL=" + hubB + "'\n",
			nil, []string{hubA, hubB, "TOKA"}},
		{"two settings on one line", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=FAKE\nNOTE='x' ANTHROPIC_BASE_URL=http://gw:1\n",
			nil, []string{"FAKE"}},
		// Docker Compose skips such a space and then reads the quotes.
		{"a no-break space before the quotes", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=FAKE\nNOTE=\u00a0'x' ANTHROPIC_BASE_URL=http://gw:1\n",
			nil, []string{"FAKE"}},
		{"no closing quote", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=FAKE\nARCH_HUB_URL='" + hubA + "\n",
			nil, []string{hubA, "FAKE"}},
		{"a lower-case name is no problem", "CLAUDE_PROVIDER=anthropic\nhttp_proxy=x\nANTHROPIC_API_KEY=FAKE\n",
			[]string{"ANTHROPIC_API_KEY=FAKE"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envPath := setupSandbox(t)
			saveEarlierSetup(t, envPath, tt.env, &config.Config{})
			printed := runSetupCmd(t, "", "--non-interactive", "--provider", "anthropic")
			env := readText(t, envPath)
			for _, line := range tt.want {
				wantLine(t, env, line)
			}
			for _, text := range tt.gone {
				wantNoText(t, env, text)
			}
			if len(tt.want) == 0 {
				wantText(t, printed, "Not kept from the old askbox.env: ")
			}
		})
	}
}

// The hub in config.json may be an old one, so it goes too, and setup says so.
func TestSecondSetupWithUnreadableHub(t *testing.T) {
	for name, line := range map[string]string{
		"a variable in the hub":      "ARCH_HUB_URL=https://gitlab.com/$grp/h.git",
		"hub behind another setting": "NOTE='x' ARCH_HUB_URL=https://gitlab.com/o/new.git",
		"no hub, a line of text":     "my notes",
	} {
		t.Run(name, func(t *testing.T) {
			envPath := setupSandbox(t)
			saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER=anthropic\n"+line+"\n", &config.Config{ArchHub: &config.ArchHubConfig{URL: testHub}})
			printed := runSetupCmd(t, "", "--non-interactive", "--provider", "anthropic")
			wantNoText(t, readText(t, envPath), "ARCH_HUB_URL")
			if hub := config.LoadFile().ArchHub; hub != nil {
				t.Errorf("config.json still has hub %q", hub.URL)
			}
			wantText(t, printed, "The arch-hub is dropped from config.json too")
		})
	}
}

// config.json gets a URL the user gives, also when askbox.env has the same one.
func TestSecondSetupSavesGivenURLs(t *testing.T) {
	const hub, proxy = "https://gitlab.com/o/new.git", "http://p:4000"
	tests := []struct {
		name, stdin string
		args        []string
	}{
		{"flags", "", []string{"--non-interactive", "--provider", "litellm", "--arch-hub", hub, "--proxy-url", proxy}},
		{"typed", proxy + "\n\n\n" + hub + "\n\n", []string{"--provider", "litellm"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envPath := setupSandbox(t)
			saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER=litellm\nANTHROPIC_BASE_URL="+proxy+"\nARCH_HUB_URL="+hub+"\n",
				&config.Config{ArchHub: &config.ArchHubConfig{URL: testHub}})
			runSetupCmd(t, tt.stdin, tt.args...)
			cfg := config.LoadFile()
			if cfg.ArchHub == nil || cfg.ArchHub.URL != hub || cfg.Provider.ProxyURL != proxy {
				t.Errorf("config.json has not the given URLs:\n%s", readText(t, config.Path()))
			}
		})
	}
}

func TestSecondSetupNamesWhatItDropsWithJSON(t *testing.T) {
	envPath := setupSandbox(t)
	t.Cleanup(func() { output.JSONMode = false })
	saveEarlierSetup(t, envPath, "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=FAKE\nARCH_HUB_URL=\"https://gitlab.com/o/h.git\n",
		&config.Config{ArchHub: &config.ArchHubConfig{URL: testHub}})
	printed := runSetupCmd(t, "", "--json", "--non-interactive", "--provider", "anthropic")
	wantText(t, printed, "Not kept from the old askbox.env: ANTHROPIC_API_KEY")
	wantText(t, printed, "The arch-hub is dropped from config.json too")
}

func TestSecondSetupWithOnlyEnterChangesNothing(t *testing.T) {
	const hub = "\nhttps://gitlab.com/o/hub.git\n"
	firstSetups := map[string]string{ // what the user types
		"anthropic":           "1\nFAKE-KEY\nopus" + hub,
		"litellm":             "3\nhttp://proxy:4000\nFAKE-KEY\nmy-model" + hub,
		"bedrock iam-role":    "2\neu-west-1\n1\nglobal.anthropic.claude-sonnet-5-5" + hub,
		"bedrock access-keys": "2\neu-west-1\n2\nFAKE-ID\nFAKE-SECRET\nopus" + hub,
		"bedrock profile":     "2\nus-gov-west-1\n3\nteam\nopus" + hub,
		"bedrock api-keys":    "2\neu-west-1\n4\nFAKE-KEY\nhaiku" + hub,
	}
	for name, typed := range firstSetups {
		t.Run(name, func(t *testing.T) {
			envPath := setupSandbox(t)
			runSetupCmd(t, typed)
			env, cfg := readText(t, envPath), readText(t, config.Path())

			printed := runSetupCmd(t, strings.Repeat("\n", 10))

			if got := readText(t, envPath); got != env {
				t.Errorf("askbox.env is now:\n%s\nwas:\n%s", got, env)
			}
			if got := readText(t, config.Path()); got != cfg {
				t.Errorf("config.json is now:\n%s\nwas:\n%s", got, cfg)
			}
			provider, _, _ := strings.Cut(name, " ")
			wantText(t, printed, "Provider [1/2/3] (Enter keeps "+provider+"): ")
		})
	}
}

// The user presses Enter at every prompt, or picks another provider first.
func TestSecondSetupOffersSavedValues(t *testing.T) {
	bedrock := config.ProviderConfig{Name: "bedrock", Region: "eu-west-1", AuthMethod: "iam-role", Model: "opus"}
	const bedrockEnv = "CLAUDE_PROVIDER=bedrock\nAWS_REGION=eu-west-1\nANTHROPIC_MODEL=us.anthropic.claude-opus-5-5\n"
	tests := []struct {
		name   string
		env    string // askbox.env before
		saved  config.ProviderConfig
		choice string // typed at the provider prompt
		want   []string
	}{
		{"region and model changed in askbox.env",
			"CLAUDE_PROVIDER=bedrock\nAWS_REGION='us-west-2' # new\nANTHROPIC_MODEL=us.anthropic.claude-haiku-5-5\n", bedrock, "",
			[]string{"AWS_REGION='us-west-2' # new", "ANTHROPIC_MODEL=us.anthropic.claude-haiku-5-5"}},
		{"provider changed in askbox.env", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_API_KEY=FAKE\n", bedrock, "",
			[]string{"CLAUDE_PROVIDER=anthropic", "ANTHROPIC_API_KEY=FAKE", "ANTHROPIC_MODEL=claude-opus-5-5"}},
		{"no askbox.env", "", bedrock, "",
			[]string{"CLAUDE_PROVIDER=bedrock", "AWS_REGION=eu-west-1", "ANTHROPIC_MODEL=us.anthropic.claude-opus-5-5"}},

		{"an alias fits another provider", bedrockEnv, bedrock, "anthropic",
			[]string{"ANTHROPIC_MODEL=claude-opus-5-5"}},
		{"a full ID does not", "CLAUDE_PROVIDER=litellm\nANTHROPIC_MODEL=my-model\n",
			config.ProviderConfig{Name: "litellm", Model: "my-model"}, "bedrock",
			[]string{"ANTHROPIC_MODEL=us.anthropic.claude-sonnet-5-5"}},
		{"an ID in the form of another provider", "CLAUDE_PROVIDER=bedrock\nANTHROPIC_MODEL=claude-opus-5-5\n",
			config.ProviderConfig{Name: "bedrock"}, "",
			[]string{"ANTHROPIC_MODEL=us.anthropic.claude-sonnet-5-5"}},

		{"a retired model", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_MODEL=claude-3-opus-20240229\n",
			config.ProviderConfig{Name: "anthropic", Model: "claude-3-opus-20240229"}, "",
			[]string{"ANTHROPIC_MODEL=claude-sonnet-5-5"}},
		{"an alias whose old ID is retired", "CLAUDE_PROVIDER=bedrock\nANTHROPIC_MODEL=us.anthropic.claude-opus-4-20250514-v1:0\n", bedrock, "",
			[]string{"ANTHROPIC_MODEL=us.anthropic.claude-opus-5-5"}},
		{"provider changed in askbox.env, but not the model", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_MODEL=us.anthropic.claude-opus-5-5\n", bedrock, "",
			[]string{"ANTHROPIC_MODEL=claude-opus-5-5"}},
		{"a LiteLLM model with a space", "CLAUDE_PROVIDER=litellm\nANTHROPIC_MODEL=my model\n",
			config.ProviderConfig{Name: "litellm", Model: "my model"}, "",
			[]string{"ANTHROPIC_MODEL=my model"}},
		{"a key in the place of the model", "CLAUDE_PROVIDER=anthropic\nANTHROPIC_MODEL=sk-ant-FAKE\n",
			config.ProviderConfig{Name: "anthropic", Model: "opus"}, "",
			[]string{"ANTHROPIC_MODEL=claude-opus-5-5"}},
		{"a login in the place of the model", "CLAUDE_PROVIDER=litellm\nANTHROPIC_MODEL=http://u:FAKE@h/claude-x\n",
			config.ProviderConfig{Name: "litellm"}, "",
			[]string{"ANTHROPIC_MODEL=claude-sonnet-5-5"}},
		{"a URL in the place of the model", "CLAUDE_PROVIDER=litellm\nANTHROPIC_MODEL=https://fake.h/claude-x\n",
			config.ProviderConfig{Name: "litellm"}, "",
			[]string{"ANTHROPIC_MODEL=claude-sonnet-5-5"}},
		{"a long-context model set in askbox.env", "CLAUDE_PROVIDER=litellm\nANTHROPIC_MODEL=vertex_ai/claude-opus-5-5[1m]\n",
			config.ProviderConfig{Name: "litellm", Model: "sonnet"}, "",
			[]string{"ANTHROPIC_MODEL=vertex_ai/claude-opus-5-5[1m]"}},
		{"an alias set in askbox.env", "CLAUDE_PROVIDER=bedrock\nANTHROPIC_MODEL=haiku\n", bedrock, "",
			[]string{"ANTHROPIC_MODEL=us.anthropic.claude-haiku-5-5"}},
		{"a Bedrock ARN for anthropic", "CLAUDE_PROVIDER=anthropic\n",
			config.ProviderConfig{Name: "anthropic", Model: "arn:aws:bedrock:us-east-1:1:application-inference-profile/ab"}, "",
			[]string{"ANTHROPIC_MODEL=claude-sonnet-5-5"}},
		{"names setup does not know", "CLAUDE_PROVIDER=bedrok\nAWS_REGION=nowhere\n",
			config.ProviderConfig{Name: "bedrok"}, "",
			[]string{"CLAUDE_PROVIDER=anthropic"}},
		{"an auth method and region setup does not know", "CLAUDE_PROVIDER=bedrock\nAWS_REGION=nowhere\n",
			config.ProviderConfig{Name: "bedrock", Region: "nowhere", AuthMethod: "access_keys"}, "",
			[]string{"CLAUDE_PROVIDER=bedrock", "AWS_REGION=us-east-1"}},
		// config.json and the screen must not get the second setting.
		{"two settings on one line",
			"CLAUDE_PROVIDER=bedrock\nAWS_REGION=eu-west-1 A_KEY=FAKE\nANTHROPIC_MODEL=opus A_KEY=FAKE\n",
			config.ProviderConfig{Name: "bedrock"}, "",
			[]string{"AWS_REGION=us-east-1", "ANTHROPIC_MODEL=us.anthropic.claude-sonnet-5-5"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envPath := setupSandbox(t)
			saveEarlierSetup(t, envPath, tt.env, &config.Config{Provider: &tt.saved})

			printed := runSetupCmd(t, tt.choice+strings.Repeat("\n", 10))

			env := readText(t, envPath)
			for _, line := range tt.want {
				wantLine(t, env, line)
			}
			wantNoText(t, printed+readText(t, config.Path()), "FAKE")
			wantNoText(t, printed+readText(t, config.Path()), "access_keys")
		})
	}
}

func TestFirstSetupOffersTheDefaults(t *testing.T) {
	setupSandbox(t)
	printed := runSetupCmd(t, "bedrock\n\n\n\n\n")
	for _, prompt := range []string{"Provider [1/2/3]: ", "AWS Region [us-east-1]: ", "Auth method [1/2/3/4]: ", "Model [sonnet]: "} {
		wantText(t, printed, prompt)
	}
}

// wantPort checks both files: config.json, where ask looks for askbox, and
// docker-compose.yml, where askbox gets its port.
func wantPort(t *testing.T, port string) {
	t.Helper()
	if got, want := config.LoadFile().ServerURL, "http://localhost:"+port; got != want {
		t.Errorf("config.json has serverUrl %q, want %q", got, want)
	}
	compose := readText(t, filepath.Join(config.DataDir(), "docker-compose.yml"))
	wantLine(t, compose, "      - ASKBOX_PORT="+port)
	wantText(t, compose, "http://localhost:"+port+"/health")
}

func TestSecondSetupKeepsPort(t *testing.T) {
	for name, noPort := range map[string][]string{
		"Enter at every prompt": nil,
		"non-interactive":       {"--non-interactive", "--provider", "anthropic"},
		"agent mode":            {"--for-agent", "--provider", "anthropic"},
	} {
		t.Run(name, func(t *testing.T) {
			setupSandbox(t)
			t.Setenv("ASKBOX_PORT", "7000") // setup reads neither of the two
			t.Setenv("ASK_SERVER_URL", "http://localhost:7100")
			enter := strings.Repeat("\n", 10)
			runSetupCmd(t, enter, "--port", "9000")
			wantPort(t, "9000")

			printed := runSetupCmd(t, enter, noPort...)
			wantPort(t, "9000")
			wantText(t, printed, "Kept the saved port 9000")

			runSetupCmd(t, enter, append(noPort, "--port", "9100")...)
			wantPort(t, "9100")
			runSetupCmd(t, enter, append(noPort, "--port", "8082")...)
			wantPort(t, "8082")
		})
	}
}

func TestSecondSetupStartsDockerOnSavedPort(t *testing.T) {
	setupSandbox(t)
	// A docker that only notes the port it would start askbox on.
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	script := "#!/bin/sh\n[ \"$1\" = compose ] && grep ASKBOX_PORT= docker-compose.yml >'" + started + "'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	setup := []string{"--skip-docker=false", "--non-interactive", "--provider", "anthropic"}
	runSetupCmd(t, "", append(setup, "--port", "9000")...)
	runSetupCmd(t, "", setup...)
	wantPort(t, "9000")
	wantLine(t, readText(t, started), "      - ASKBOX_PORT=9000")
}

// Setup takes a port only from a URL that can be the local askbox itself. It names
// serverUrl if it replaces any other one.
func TestSecondSetupPortFromSavedURL(t *testing.T) {
	tests := []struct {
		url, port string
		replaced  bool
	}{
		{"http://localhost:9000", "9000", false},
		{"http://localhost:9000/", "9000", false},
		{"http://127.0.0.1:9000", "9000", false},
		{"http://localhost:09000", "09000", false}, // from --port 09000, and it works
		{"", "8082", false},

		{"http://askbox.internal:9000", "8082", true},
		{"http://localhost.corp:9000", "8082", true},
		{"http://localhost:9000@askbox.internal", "8082", true},
		{"http://localhost", "8082", true},
		{"http://localhost:", "8082", true},
		{"http://localhost:0", "8082", true},
		{"http://localhost:99999", "8082", true},
		// askbox has no TLS, login or path, so these are another server in front of it.
		{"https://localhost:9000", "8082", true},
		{"http://user:SECRET@localhost:9000", "8082", true},
		{"http://localhost:9000/askbox", "8082", true},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			envPath := setupSandbox(t)
			saveEarlierSetup(t, envPath, "", &config.Config{ServerURL: tt.url})
			printed := runSetupCmd(t, "", "--non-interactive", "--provider", "anthropic")
			wantPort(t, tt.port)
			wantNoText(t, printed, "user:SECRET") // the temp dir in the text has the name without the colon
			if got := strings.Contains(printed, "The saved serverUrl is replaced"); got != tt.replaced {
				t.Errorf("setup names serverUrl: %v, want %v:\n%s", got, tt.replaced, printed)
			}
		})
	}
}
