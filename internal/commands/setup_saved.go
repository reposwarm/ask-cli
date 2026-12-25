package commands

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/reposwarm/ask-cli/internal/config"
)

// savedSetup is what an earlier setup left in askbox.env. A new setup writes that
// file anew; the rules for what it keeps are all here:
//
//   - Arch-hub: kept unless there is a new one (keptHub).
//   - GitHub token: kept with its hub only (keptToken).
//   - Provider key: kept with its provider, auth method and address only (keptKey, addKey).
//   - Provider, region and model: offered at their prompts, if valid (provider, region, model).
//   - Port: kept if serverUrl in config.json is a local askbox (localPort).
//   - A kept URL is not copied to config.json, which other users can read (runSetup).
//   - A kept line is written back as it was (restoreLines).
//   - Setup names every other setting it leaves out (dropped).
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

// provider returns the saved provider, or "" if there is none that setup knows. As for
// the hub, askbox.env comes before config.json (old).
func (s savedSetup) provider(old config.ProviderConfig) string {
	for _, name := range []string{s.value("CLAUDE_PROVIDER"), old.Name} {
		if slices.Contains(providerNames, name) {
			return name
		}
	}
	return ""
}

var awsRegion = regexp.MustCompile(`^[a-z]+(-[a-z]+)+-[0-9]+$`)

// region returns the saved AWS region, or "" if there is none that looks like one.
func (s savedSetup) region(old config.ProviderConfig) string {
	for _, name := range []string{s.value("AWS_REGION"), old.Region} {
		if awsRegion.MatchString(name) {
			return name
		}
	}
	return ""
}

// claudeID is what a Claude model ID looks like, such as vertex_ai/claude-x. Other text
// in ANTHROPIC_MODEL may be a secret, and an offered model goes to the screen and to
// config.json.
var claudeID = regexp.MustCompile(`^([a-z0-9_.:-]+/)*[a-z0-9_.:-]*claude-[a-z0-9.:-]+(\[1m\])?$`)

// model returns the saved model if it fits provider, else "". An alias fits every
// provider, a full ID only the provider it was saved with.
func (s savedSetup) model(old config.ProviderConfig, provider string) string {
	model, savedWith := old.Model, old.Name

	// Another Claude ID or alias in askbox.env comes first: the user changed it there.
	id, askboxProvider := s.value("ANTHROPIC_MODEL"), s.provider(old)
	isModel := isAlias(id) || (claudeID.MatchString(id) && canUse(askboxProvider, id))
	if isModel && id != config.ResolveModelAlias(askboxProvider, model) {
		model, savedWith = id, askboxProvider
	}

	if isAlias(model) || (savedWith == provider && canUse(provider, model)) {
		return model
	}
	return ""
}

func isAlias(model string) bool {
	return slices.Contains(config.AliasNames(), model)
}

// canUse reports whether provider can take the full model ID id.
func canUse(provider, id string) bool {
	if config.IsRetiredModel(id) || strings.ContainsAny(id, "\r\n") {
		return false
	}
	switch provider {
	case "anthropic":
		return !strings.Contains(id, "anthropic.") && !strings.HasPrefix(id, "arn:")
	case "bedrock":
		return !strings.HasPrefix(id, "claude-")
	}
	return true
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

const defaultPort = "8082"

// localURL is how the URL of a local askbox looks. askbox has no TLS, no login and no
// path of its own, so a URL with one of these is another server, maybe in front of it.
var localURL = regexp.MustCompile(`^(?i:http://(?:localhost|127\.0\.0\.1)):([0-9]+)/?$`)

// localPort returns the port in serverURL if that is the URL of a local askbox, else "".
func localPort(serverURL string) string {
	m := localURL.FindStringSubmatch(serverURL)
	if m == nil {
		return ""
	}
	if n, err := strconv.ParseUint(m[1], 10, 16); err != nil || n == 0 {
		return "" // no such port
	}
	return m[1]
}

// warnSaved tells what happens to saved settings, on stderr. Unlike output.Warning it
// does so with --json too: what setup drops is gone.
func warnSaved(msg string) {
	fmt.Fprintf(os.Stderr, "⚠️  %s\n", msg)
}
