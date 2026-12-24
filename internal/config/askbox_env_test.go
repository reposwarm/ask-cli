package config

import (
	"os"
	"path/filepath"
	"testing"
)

// The values are what `docker compose config` (v5.8.1) reads, except that a
// value starting with # counts as none here.
func TestReadEnvValue(t *testing.T) {
	readable := map[string]string{
		`abc`:             `abc`,
		`abc # c`:         `abc`,
		`abc#d`:           `abc#d`,
		`a'b # c'`:        `a'b`,
		`'abc' # not 'x'`: `abc`,
		`"abc" # "x"`:     `abc`,
		`'a # b' # c`:     `a # b`,
		`'a$b'`:           `a$b`,
		`'abc'# c`:        `abc`,
		`"" # none`:       ``,
		`# put key`:       ``,
		``:                ``,
	}
	for text, want := range readable {
		got := readEnvValue(text)
		if got != (EnvLine{Value: want, Text: text}) {
			t.Errorf("%s: got %+v, want value %q", text, got, want)
		}
	}
	for _, text := range []string{`'abc`, `'abc'def`, `'abc' def`, `'a\'b'`, `"a\nb"`, `"a$b"`, `a$b`, "abc\t# c", `'`} {
		if got := readEnvValue(text); !got.Unreadable || got.Value != "" {
			t.Errorf("%s: got %+v, want it unreadable", text, got)
		}
	}
}

func TestLoadAskboxEnvNames(t *testing.T) {
	t.Setenv("ASK_DATA_DIR", t.TempDir())
	env := "# comment\r\nA=1\r\nexport B = 2\nA=3\nC: 4\nsecret==\n"
	if err := os.WriteFile(filepath.Join(DataDir(), "askbox.env"), []byte(env), 0600); err != nil {
		t.Fatal(err)
	}
	lines, err := LoadAskboxEnv()
	if err != nil {
		t.Fatal(err)
	}
	// The last of two lines counts, as in Docker Compose.
	if len(lines) != 4 || lines["A"].Value != "3" || lines["B"].Value != "2" || !lines["line 5"].Unreadable || !lines["line 6"].Unreadable {
		t.Errorf("got %+v", lines)
	}
}
