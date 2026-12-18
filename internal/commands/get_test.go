package commands

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// `ask get --help` names --no-wait: with it, a job that is still running is
// reported once and the command returns instead of polling.
func TestGetNoWaitReturnsWithoutPolling(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		json.NewEncoder(w).Encode(map[string]string{"id": "j1", "status": "running"})
	}))
	defer srv.Close()

	dir := t.TempDir()
	t.Setenv("ASK_CONFIG_DIR", dir)
	t.Setenv("ASK_SERVER_URL", "")
	cfg := `{"serverUrl":"` + srv.URL + `"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}

	rootCmd.SetArgs([]string{"get", "j1", "--no-wait"})
	t.Cleanup(func() { rootCmd.SetArgs(nil); noWaitFlag = false })
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("ask get j1 --no-wait: %v", err)
	}
	if requests != 1 {
		t.Errorf("askbox was asked %d times, want 1 (no polling)", requests)
	}
}
