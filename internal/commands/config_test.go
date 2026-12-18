package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/reposwarm/ask-cli/internal/config"
)

const envServerURL = "http://from-env:9999"

// runConfigSetModel runs `ask config set model sonnet` with ASK_SERVER_URL set
// and returns the serverUrl that ended up in config.json.
func runConfigSetModel(t *testing.T, dir string) string {
	t.Helper()
	t.Setenv("ASK_CONFIG_DIR", dir)
	t.Setenv("ASK_SERVER_URL", envServerURL)

	rootCmd.SetArgs([]string{"config", "set", "model", "sonnet"})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("ask config set model sonnet: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		ServerURL string `json:"serverUrl"`
		Model     string `json:"model"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Model != "sonnet" {
		t.Errorf("saved model is %q, want sonnet", saved.Model)
	}
	return saved.ServerURL
}

// ASK_SERVER_URL is an override for one run. `ask config set` on another key
// must not write it into config.json.
func TestConfigSetKeepsSavedServerURL(t *testing.T) {
	dir := t.TempDir()
	fileURL := "http://from-file:8082"
	cfg := `{"serverUrl":"` + fileURL + `"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}

	if got := runConfigSetModel(t, dir); got != fileURL {
		t.Errorf("config.json serverUrl is %q after config set, want %q", got, fileURL)
	}
}

// The same on a first run, when there is no config.json yet.
func TestConfigSetFirstRunDoesNotSaveEnvServerURL(t *testing.T) {
	dir := t.TempDir()

	if got := runConfigSetModel(t, dir); got == envServerURL {
		t.Errorf("config.json serverUrl is the ASK_SERVER_URL value %q", got)
	}
	// The override still applies when the config is read for a run.
	if got := config.Load().ServerURL; got != envServerURL {
		t.Errorf("Load().ServerURL is %q, want the ASK_SERVER_URL value %q", got, envServerURL)
	}
}
