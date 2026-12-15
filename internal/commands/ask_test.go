package commands

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// The model a question carries to askbox: aliases expand to the configured
// provider's ID form; with no provider they are sent as typed.
func TestAskSendsResolvedModel(t *testing.T) {
	tests := []struct {
		provider, flag, want string
	}{
		{"bedrock", "sonnet", "us.anthropic.claude-sonnet-5-5"},
		{"bedrock", "opus-4.6", "us.anthropic.claude-opus-4-6-v1"},
		{"anthropic", "haiku", "claude-haiku-5-5"},
		{"litellm", "fable", "claude-fable-5-2"},
		{"bedrock", "global.anthropic.claude-sonnet-5-5", "global.anthropic.claude-sonnet-5-5"},
		{"", "opus", "opus"},
	}
	for _, tt := range tests {
		var got string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Model string `json:"model"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			got = body.Model
			json.NewEncoder(w).Encode(map[string]string{"id": "j1", "status": "queued"})
		}))

		dir := t.TempDir()
		t.Setenv("ASK_CONFIG_DIR", dir)
		t.Setenv("ASK_DATA_DIR", dir)
		cfg := `{"serverUrl":"` + srv.URL + `"}`
		if tt.provider != "" {
			cfg = `{"serverUrl":"` + srv.URL + `","provider":{"name":"` + tt.provider + `"}}`
		}
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}

		rootCmd.SetArgs([]string{"--no-wait", "--model", tt.flag, "hi"})
		err := rootCmd.Execute()
		rootCmd.SetArgs(nil)
		modelFlag, noWaitFlag = "", false
		srv.Close()
		if err != nil {
			t.Fatalf("%s/%s: %v", tt.provider, tt.flag, err)
		}
		if got != tt.want {
			t.Errorf("provider %q --model %q sent %q, want %q", tt.provider, tt.flag, got, tt.want)
		}
	}
}
