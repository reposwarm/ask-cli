package commands

import (
	"os"
	"path/filepath"
	"testing"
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
