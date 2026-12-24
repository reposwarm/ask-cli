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
	Number     int    // in the file, from 1
	Value      string // what Docker Compose reads; "" if Unreadable
	Text       string // all that stands behind the =, to write the line back as it was
	Unreadable bool   // setup cannot tell for certain what Docker Compose reads
}

// envAssignment matches the forms Docker Compose takes: NAME=value, NAME: value, and
// NAME alone, which takes the value from the shell. `export` may stand in front.
var envAssignment = regexp.MustCompile(`^(?:export\s+)?([\w.-]+)\s*(?:([=:])\s*(.*))?$`)

// LoadAskboxEnv reads the askbox env file that an earlier `ask setup` wrote, by
// variable name. As in Docker Compose, the last of two lines with one name counts.
// If a line has no name, or a quote stays open, setup cannot tell where the settings
// start and end, so then every line is unreadable.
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
	broken := false
	content := strings.TrimPrefix(string(data), "\ufeff") // byte order mark
	for i, text := range strings.Split(content, "\n") {
		text = strings.TrimSpace(text)
		if text == "" || text[0] == '#' {
			continue
		}
		name, line := text, EnvLine{Unreadable: true}
		m := envAssignment.FindStringSubmatch(text)
		if m == nil {
			broken = true
		} else {
			name = m[1]
			if m[2] != "" {
				line = readEnvValue(m[3])
				broken = broken || hasOpenQuote(m[3])
			}
		}
		line.Number = i + 1
		lines[name] = line
	}
	if broken {
		for name, line := range lines {
			lines[name] = EnvLine{Number: line.Number, Unreadable: true}
		}
	}
	return lines, nil
}

// hasOpenQuote reports whether a quoted value goes on in the next line.
func hasOpenQuote(text string) bool {
	if text == "" || (text[0] != '\'' && text[0] != '"') {
		return false
	}
	quote := text[:1]
	return !strings.Contains(strings.ReplaceAll(text[1:], `\`+quote, ""), quote)
}

// readEnvValue reads the text behind the = of an env file line:
//   - A quoted value ends at the next quote of the same kind. Only a comment may follow.
//   - A value without quotes ends at a # with a space before it.
//   - A # with a space behind it is a comment, so there is no value. Docker Compose
//     reads it as the value, so any other text that starts with # is unreadable.
//   - Docker Compose replaces a $ (unless in single quotes) and may replace a
//     backslash in quotes, so such a value is unreadable.
func readEnvValue(text string) EnvLine {
	unreadable := EnvLine{Text: text, Unreadable: true}
	if text == "" || text == "#" || strings.HasPrefix(text, "# ") {
		return EnvLine{Text: text}
	}
	if text[0] == '#' {
		return unreadable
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
