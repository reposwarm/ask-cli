package commands

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/reposwarm/ask-cli/internal/config"
)

// savedSetup is what an earlier setup left in askbox.env. A new setup writes that
// file anew; the rules for what it keeps are all here:
//
//   - Arch-hub: kept unless there is a new one (keptHub).
//   - GitHub token: kept with its hub only (keptToken).
//   - Provider key: kept with its provider, auth method and address only (keptKey, addKey).
//   - A saved URL that may hold a login stays out of config.json (onlyInEnv).
//   - A kept line is written back as it was (restoreLines).
//   - Setup names every other line it leaves out (dropped).
type savedSetup map[string]config.EnvLine

func (s savedSetup) value(name string) string {
	return s[name].Value
}

// has reports whether the line name sets anything, readable or not.
func (s savedSetup) has(name string) bool {
	return s[name].Value != "" || s[name].Unreadable
}

func (s savedSetup) allUnreadable() bool {
	for _, line := range s {
		if !line.Unreadable {
			return false
		}
	}
	return len(s) > 0
}

// keptHub returns the saved arch-hub. askbox.env comes first: that is where a user
// moves askbox to another hub. If its line, or the whole file, is unreadable, the hub
// in config.json may be an old one, so no hub is kept.
func (s savedSetup) keptHub(cfg *config.Config) string {
	if s.has("ARCH_HUB_URL") || s.allUnreadable() {
		return s.value("ARCH_HUB_URL")
	}
	if cfg.ArchHub != nil {
		return cfg.ArchHub.URL
	}
	return ""
}

// keptToken returns the saved GitHub token if archHub is the hub it was saved with.
func (s savedSetup) keptToken(archHub string) string {
	if archHub == "" || archHub != s.value("ARCH_HUB_URL") {
		return ""
	}
	return s.value("GITHUB_TOKEN")
}

// keptKey returns the names of the saved provider key, or none if the key does not
// belong to this provider, auth method (bedrock) and proxy URL (litellm).
func (s savedSetup) keptKey(provider, authMethod, proxyURL string) []string {
	if s.value("CLAUDE_PROVIDER") != provider {
		return nil
	}
	if provider != "litellm" {
		proxyURL = "" // setup writes it for litellm only
	}
	if !s.hasAddress(proxyURL) {
		return nil
	}

	var names []string
	switch {
	case provider == "anthropic":
		names = []string{"ANTHROPIC_API_KEY"}
	case provider == "litellm":
		names = []string{"LITELLM_API_KEY"}
	case provider == "bedrock" && authMethod == "access-keys":
		names = []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"}
		if s.has("AWS_SESSION_TOKEN") {
			names = append(names, "AWS_SESSION_TOKEN") // the pair does not work without it
		}
	case provider == "bedrock" && authMethod == "profile":
		names = []string{"AWS_PROFILE"}
	case provider == "bedrock" && authMethod == "api-keys":
		names = []string{"AWS_BEARER_TOKEN_BEDROCK"}
	}
	for _, name := range names {
		if s.value(name) == "" {
			return nil // all of a key or nothing
		}
	}
	return names
}

// addKey puts the saved key into vars and returns the names it kept. If setup got any
// part of a new key it keeps none: a new key ID must not get the old secret.
func (s savedSetup) addKey(vars map[string]string, names []string) []string {
	for _, name := range names {
		if vars[name] != "" {
			return nil
		}
	}
	for _, name := range names {
		vars[name] = s.value(name)
	}
	return names
}

var addressName = regexp.MustCompile(`_BASE_URL$|ENDPOINT_URL`)

// hasAddress reports whether the saved key went to baseURL ("": the provider's own
// address), and to no other address added by hand.
func (s savedSetup) hasAddress(baseURL string) bool {
	for name := range s {
		if addressName.MatchString(name) && name != "ANTHROPIC_BASE_URL" && s.has(name) {
			return false
		}
	}
	saved := s["ANTHROPIC_BASE_URL"]
	return !saved.Unreadable && saved.Value == baseURL
}

// restoreLines gives each variable whose value did not change the text it was saved
// with, quotes and all: without its quotes Docker Compose may read another value.
func (s savedSetup) restoreLines(vars map[string]string) {
	for name, value := range vars {
		if value != "" && value == s.value(name) {
			vars[name] = s[name].Text
		}
	}
}

// settingName is what a setting looks like. Any other name may be a piece of a secret.
var settingName = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)+$`)

// dropped names the saved lines that setup could not read, and those that vars has no
// value for.
func (s savedSetup) dropped(vars map[string]string) []string {
	var names []string
	for name, line := range s {
		_, hasValue := vars[name]
		if !s.has(name) || (hasValue && !line.Unreadable) {
			continue
		}
		if !settingName.MatchString(name) {
			name = fmt.Sprintf("line %d", line.Number)
		}
		if line.Unreadable {
			name += " (setup cannot read it for certain)"
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// mayHoldLogin reports whether url may hold a password or token. The user in
// git@host and ssh://git@host is none.
func mayHoldLogin(url string) bool {
	url = strings.TrimPrefix(strings.TrimPrefix(url, "ssh://"), "git@")
	return strings.ContainsAny(url, "@?")
}

// onlyInEnv reports whether url comes from the saved line name and may hold a login.
// Other users can read config.json, so it must stay out of there.
func (s savedSetup) onlyInEnv(name, url string) bool {
	return url == s.value(name) && mayHoldLogin(url)
}
