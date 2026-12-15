package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// knownGood is the agreed RepoSwarm model table (reposwarm-api providers.json).
// Every Bedrock ID here was ACTIVE in `aws bedrock list-inference-profiles`
// (us-east-1) on 2026-12-15.
var knownGood = map[string]bool{
	"claude-sonnet-5-5": true, "us.anthropic.claude-sonnet-5-5": true,
	"claude-opus-5-5": true, "us.anthropic.claude-opus-5-5": true,
	"claude-haiku-5-5": true, "us.anthropic.claude-haiku-5-5": true,
	"claude-fable-5-2": true, "us.anthropic.claude-fable-5-2": true,
	"claude-sonnet-4-6": true, "us.anthropic.claude-sonnet-4-6": true,
	"claude-opus-4-6": true, "us.anthropic.claude-opus-4-6-v1": true,
}

// retiredOrFake are IDs RepoSwarm shipped that are retired or never existed.
var retiredOrFake = []string{
	"claude-sonnet-4-20250514", "claude-opus-4-20250514", "claude-3-7-sonnet-20250219",
	"claude-3-5-sonnet-20241022", "claude-3-5-sonnet-20240620", "claude-3-5-haiku-20241022",
	"claude-3-opus-20240229", "claude-3-sonnet-20240229", "claude-3-haiku-20240307",
	"claude-haiku-4-5-20241022", "claude-2.1", "claude-instant-1.2",
	"us.anthropic.claude-sonnet-4-20250514-v1:0", "us.anthropic.claude-opus-4-20250514-v1:0",
	"us.anthropic.claude-3-5-haiku-20241022-v1:0", "anthropic.claude-3-haiku-20240307-v1:0",
	"us.anthropic.claude-opus-4-6", "us.anthropic.claude-opus-4-6-v1:0", "us.anthropic.claude-haiku-4-5",
}

func TestEveryAliasResolvesToKnownGoodID(t *testing.T) {
	for _, provider := range []string{"anthropic", "bedrock", "litellm"} {
		for _, alias := range AliasNames() {
			got := ResolveModelAlias(provider, alias)
			if !knownGood[got] {
				t.Errorf("%s/%s -> %q, not in the agreed model table", provider, alias, got)
			}
			if IsRetiredModel(got) {
				t.Errorf("%s/%s -> %q, which is retired or fake", provider, alias, got)
			}
			if isBedrock := strings.HasPrefix(got, "us.anthropic."); isBedrock != (provider == "bedrock") {
				t.Errorf("%s/%s -> %q, wrong ID form for the provider", provider, alias, got)
			}
		}
	}
	if len(AliasNames()) != len(ModelAliases) {
		t.Errorf("AliasNames has %d names, ModelAliases has %d", len(AliasNames()), len(ModelAliases))
	}
	if _, ok := ModelAliases[DefaultModelAlias]; !ok || ResolveModelAlias("anthropic", DefaultModelAlias) != "claude-sonnet-5-5" {
		t.Errorf("default alias %q should resolve to claude-sonnet-5-5", DefaultModelAlias)
	}
}

func TestUnknownModelPassesThroughUnchanged(t *testing.T) {
	for _, id := range []string{"my-proxy-model", "global.anthropic.claude-sonnet-5-5", "Sonnet", ""} {
		for _, provider := range []string{"anthropic", "bedrock", "litellm", ""} {
			if got := ResolveModelAlias(provider, id); got != id {
				t.Errorf("ResolveModelAlias(%q, %q) = %q, want unchanged", provider, id, got)
			}
		}
	}
}

func TestIsRetiredModel(t *testing.T) {
	for _, id := range retiredOrFake {
		if !IsRetiredModel(id) {
			t.Errorf("IsRetiredModel(%q) = false, want true", id)
		}
	}
	for id := range knownGood {
		if IsRetiredModel(id) {
			t.Errorf("IsRetiredModel(%q) = true, want false", id)
		}
	}
	for _, id := range []string{"sonnet", "my-proxy-model", "global.anthropic.claude-sonnet-5-5"} {
		if IsRetiredModel(id) {
			t.Errorf("IsRetiredModel(%q) = true, want false", id)
		}
	}
}

func TestStaleModelWarningsReadsButNeverRewrites(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("ASK_DATA_DIR", dataDir)
	t.Setenv("ASK_CONFIG_DIR", t.TempDir())
	envPath := filepath.Join(dataDir, "askbox.env")
	env := "CLAUDE_PROVIDER=bedrock\nANTHROPIC_MODEL=us.anthropic.claude-sonnet-4-20250514-v1:0\n"
	if err := os.WriteFile(envPath, []byte(env), 0600); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{Provider: &ProviderConfig{Name: "bedrock", Model: "us.anthropic.claude-sonnet-4-20250514-v1:0"}}
	warns := StaleModelWarnings(cfg)
	if len(warns) != 2 {
		t.Fatalf("want 2 warnings (provider model, env file), got %d: %q", len(warns), warns)
	}
	for _, w := range warns {
		if !strings.Contains(w, "retired") || !strings.Contains(w, "ask setup") || !strings.Contains(w, "sonnet") {
			t.Errorf("warning lacks the fix: %q", w)
		}
	}
	if got, _ := os.ReadFile(envPath); string(got) != env {
		t.Errorf("env file was changed: %q", got)
	}

	// An old alias in the config is fine: it now resolves to a current ID.
	if err := os.WriteFile(envPath, []byte("ANTHROPIC_MODEL=us.anthropic.claude-sonnet-5-5\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg.Provider.Model = "sonnet"
	if warns := StaleModelWarnings(cfg); len(warns) != 0 {
		t.Errorf("want no warnings for current settings, got %q", warns)
	}
}
