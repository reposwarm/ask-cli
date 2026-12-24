package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// EnvLine is one saved line of the askbox env file.
type EnvLine struct {
	Value      string // what Docker Compose reads; "" if Unreadable
	Text       string // all that stands behind the =, to write the line back as it was
	Unreadable bool   // setup cannot tell for certain what Docker Compose reads
}

// envAssignment matches NAME=value. Docker Compose allows `export` and spaces too.
var envAssignment = regexp.MustCompile(`^(?:export\s+)?([A-Z_][A-Z0-9_]*)\s*=\s*(.*)$`)

// LoadAskboxEnv reads the askbox env file that an earlier `ask setup` wrote, by
// variable name. A line with no such name is unreadable and goes under its line
// number: its text may be part of a secret.
// A missing file gives no lines. A file that cannot be read is an error, so the
// caller does not write a new one over the keys it holds.
func LoadAskboxEnv() (map[string]EnvLine, error) {
	data, err := os.ReadFile(filepath.Join(DataDir(), "askbox.env"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the saved askbox settings: %w", err)
	}
	lines := map[string]EnvLine{}
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if m := envAssignment.FindStringSubmatch(line); m != nil {
			lines[m[1]] = readEnvValue(m[2])
		} else {
			lines[fmt.Sprintf("line %d", i+1)] = EnvLine{Unreadable: true}
		}
	}
	return lines, nil
}

// readEnvValue reads the text behind the = of an env file line:
//   - A quoted value ends at the next quote of the same kind. Only a comment may follow.
//   - A value without quotes ends at a # with a space before it.
//   - A value that starts with # is a comment, so there is no value.
//   - Docker Compose replaces a $ (unless in single quotes) and may replace a
//     backslash in quotes, so such a value is unreadable.
func readEnvValue(text string) EnvLine {
	unreadable := EnvLine{Text: text, Unreadable: true}
	if text == "" || text[0] == '#' {
		return EnvLine{Text: text}
	}
	if quote := text[:1]; quote == "'" || quote == `"` {
		value, rest, closed := strings.Cut(text[1:], quote)
		rest = strings.TrimSpace(rest)
		if !closed || (rest != "" && rest[0] != '#') || strings.Contains(value, `\`) || (quote == `"` && strings.Contains(value, "$")) {
			return unreadable
		}
		return EnvLine{Value: value, Text: text}
	}
	value, _, _ := strings.Cut(text, " #")
	if strings.Contains(value, "$") || strings.Contains(value, "\t#") {
		return unreadable
	}
	return EnvLine{Value: strings.TrimSpace(value), Text: text}
}
