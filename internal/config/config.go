package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config holds the ask CLI configuration.
type Config struct {
	ServerURL string          `json:"serverUrl"`          // Askbox server URL
	Adapter   string          `json:"adapter,omitempty"`  // Default adapter (claude-agent-sdk, strands)
	Model     string          `json:"model,omitempty"`    // Default model override
	Provider  *ProviderConfig `json:"provider,omitempty"` // LLM provider settings (for local askbox)
	ArchHub   *ArchHubConfig  `json:"archHub,omitempty"`  // Arch-hub settings
}

// ProviderConfig holds LLM provider settings.
type ProviderConfig struct {
	Name          string `json:"name"`                    // anthropic, bedrock, litellm
	Region        string `json:"region,omitempty"`        // AWS region (bedrock)
	AuthMethod    string `json:"authMethod,omitempty"`    // iam-role, access-keys, profile, api-keys
	Model         string `json:"model,omitempty"`         // Model ID or alias
	ProxyURL      string `json:"proxyUrl,omitempty"`      // LiteLLM proxy URL
}

// ArchHubConfig holds arch-hub settings.
type ArchHubConfig struct {
	URL    string `json:"url,omitempty"`    // Git URL
	Branch string `json:"branch,omitempty"` // Git branch
}

// DefaultServerURL is the default askbox server address.
const DefaultServerURL = "http://localhost:8082"

// ValidKeys lists the config keys Set accepts. Provider and arch-hub settings
// are written by `ask setup`.
var ValidKeys = []string{"serverUrl", "adapter", "model"}

// configDir returns the config directory path.
func configDir() string {
	if d := os.Getenv("ASK_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "ask")
}

// DataDir returns the data directory for compose files etc.
func DataDir() string {
	if d := os.Getenv("ASK_DATA_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ask")
}

// configPath returns the full path to the config file.
func configPath() string {
	return filepath.Join(configDir(), "config.json")
}

// Load reads the config file, then applies environment overrides.
// Returns defaults if file doesn't exist.
func Load() *Config {
	cfg := LoadFile()

	// Env overrides file
	if u := os.Getenv("ASK_SERVER_URL"); u != "" {
		cfg.ServerURL = u
	}

	return cfg
}

// LoadFile reads the config file with no environment overrides. A file that
// is missing or cannot be parsed gives the defaults.
func LoadFile() *Config {
	cfg, err := LoadFileForEdit()
	if err != nil {
		return &Config{ServerURL: DefaultServerURL}
	}
	return cfg
}

// LoadFileForEdit is LoadFile for a caller that changes the config and saves
// it back. It applies no environment override, so that an override for one
// run is not written to disk. A config file that exists but cannot be parsed
// is an error, so the caller does not replace the user's settings with the
// defaults.
func LoadFileForEdit() (*Config, error) {
	cfg := &Config{
		ServerURL: DefaultServerURL,
	}

	data, err := os.ReadFile(configPath())
	if err != nil {
		return cfg, nil
	}

	var fileCfg Config
	if err := json.Unmarshal(data, &fileCfg); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %v; fix or remove it", configPath(), err)
	}

	// File values override defaults
	if fileCfg.ServerURL != "" {
		cfg.ServerURL = fileCfg.ServerURL
	}
	if fileCfg.Adapter != "" {
		cfg.Adapter = fileCfg.Adapter
	}
	if fileCfg.Model != "" {
		cfg.Model = fileCfg.Model
	}
	cfg.Provider = fileCfg.Provider
	cfg.ArchHub = fileCfg.ArchHub

	return cfg, nil
}

// Save writes the config file.
func Save(cfg *Config) error {
	dir := configDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	return os.WriteFile(configPath(), data, 0644)
}

// Set updates a single config key.
func (c *Config) Set(key, value string) error {
	switch key {
	case "serverUrl":
		c.ServerURL = value
	case "adapter":
		c.Adapter = value
	case "model":
		c.Model = value
	default:
		return fmt.Errorf("unknown config key %q (valid: %v)", key, ValidKeys)
	}
	return nil
}

// Path returns the config file path (for display).
func Path() string {
	return configPath()
}

// HasProvider returns true if a provider is configured.
func (c *Config) HasProvider() bool {
	return c.Provider != nil && c.Provider.Name != ""
}

// ModelID returns the resolved model ID from provider config or model override.
func (c *Config) ModelID() string {
	if c.Model != "" {
		return c.Model
	}
	if c.Provider != nil && c.Provider.Model != "" {
		return resolveModelAlias(c.Provider.Name, c.Provider.Model)
	}
	return ""
}

// DefaultModelAlias is the model alias `ask setup` offers by default.
const DefaultModelAlias = "sonnet"

// ModelIDs holds one model's ID in each askbox provider form.
type ModelIDs struct {
	Direct  string // Anthropic API and LiteLLM
	Bedrock string // Bedrock inference profile ID
}

// ModelAliases maps each alias to current model IDs. It is the agreed
// RepoSwarm model table (reposwarm-api src/providers.json); keep them equal.
var ModelAliases = map[string]ModelIDs{
	"sonnet":     {Direct: "claude-sonnet-5-5", Bedrock: "us.anthropic.claude-sonnet-5-5"},
	"opus":       {Direct: "claude-opus-5-5", Bedrock: "us.anthropic.claude-opus-5-5"},
	"haiku":      {Direct: "claude-haiku-5-5", Bedrock: "us.anthropic.claude-haiku-5-5"},
	"fable":      {Direct: "claude-fable-5-2", Bedrock: "us.anthropic.claude-fable-5-2"},
	"sonnet-4.6": {Direct: "claude-sonnet-4-6", Bedrock: "us.anthropic.claude-sonnet-4-6"},
	"opus-4.6":   {Direct: "claude-opus-4-6", Bedrock: "us.anthropic.claude-opus-4-6-v1"},
}

// AliasNames returns the model aliases in display order.
func AliasNames() []string {
	return []string{"sonnet", "opus", "haiku", "fable", "sonnet-4.6", "opus-4.6"}
}

// ResolveModelAlias resolves a model alias (see ModelAliases) to a full model ID
// for the given provider (anthropic, bedrock, litellm). Anything that is not an
// alias, such as a full model ID, is returned unchanged.
func ResolveModelAlias(provider, alias string) string {
	return resolveModelAlias(provider, alias)
}

func resolveModelAlias(provider, alias string) string {
	ids, ok := ModelAliases[alias]
	if !ok {
		return alias
	}
	if provider == "bedrock" {
		return ids.Bedrock
	}
	return ids.Direct
}

// retiredModelIDs are model IDs that no longer work (retired), or never existed,
// in any form RepoSwarm has shipped. Matched after normalizeModelID.
var retiredModelIDs = map[string]bool{
	"claude-sonnet-4-20250514":   true,
	"claude-opus-4-20250514":     true,
	"claude-3-7-sonnet-20250219": true,
	"claude-3-5-sonnet-20241022": true,
	"claude-3-5-sonnet-20240620": true,
	"claude-3-5-haiku-20241022":  true,
	"claude-3-opus-20240229":     true,
	"claude-3-sonnet-20240229":   true,
	"claude-3-haiku-20240307":    true,
	"claude-haiku-4-5-20241022":  true, // never existed
}

// badBedrockIDs are Bedrock IDs that were shipped by mistake and never existed.
var badBedrockIDs = map[string]bool{
	"us.anthropic.claude-opus-4-6":      true,
	"us.anthropic.claude-opus-4-6-v1:0": true,
	"us.anthropic.claude-haiku-4-5":     true,
}

// normalizeModelID strips a Bedrock region prefix, the "anthropic." prefix and
// a "-vN:M" version suffix, so a Bedrock ID can be matched like an API ID.
func normalizeModelID(id string) string {
	id = strings.TrimSpace(id)
	for _, p := range []string{"us.", "eu.", "apac.", "global.", "us-gov."} {
		if strings.HasPrefix(id, p) {
			id = id[len(p):]
			break
		}
	}
	id = strings.TrimPrefix(id, "anthropic.")
	if i := strings.LastIndex(id, "-v"); i > 0 && strings.Contains(id[i:], ":") {
		id = id[:i]
	}
	return id
}

// IsRetiredModel reports whether id names a model that is retired or never
// existed. Aliases and unknown IDs are not retired.
func IsRetiredModel(id string) bool {
	if badBedrockIDs[strings.TrimSpace(id)] {
		return true
	}
	n := normalizeModelID(id)
	return retiredModelIDs[n] ||
		strings.HasPrefix(n, "claude-3-") ||
		strings.HasPrefix(n, "claude-2") ||
		strings.HasPrefix(n, "claude-instant")
}

// StaleModelWarnings lists saved settings that name a retired model: the
// provider model and ANTHROPIC_MODEL in the askbox env file (used when a
// request names no model).
// It only reads; it never rewrites the user's files.
func StaleModelWarnings(c *Config) []string {
	var out []string
	fix := fmt.Sprintf("pick a current one, e.g. alias %q (aliases: %s)", DefaultModelAlias, strings.Join(AliasNames(), ", "))
	if c.Provider != nil && c.Provider.Model != "" && IsRetiredModel(c.Provider.Model) {
		out = append(out, fmt.Sprintf("provider model %q in %s is a retired model; re-run `ask setup` and %s", c.Provider.Model, Path(), fix))
	}
	envPath := filepath.Join(DataDir(), "askbox.env")
	if data, err := os.ReadFile(envPath); err == nil {
		if m := parseEnvFile(string(data))["ANTHROPIC_MODEL"]; m != "" && IsRetiredModel(m) {
			out = append(out, fmt.Sprintf("ANTHROPIC_MODEL=%s in %s is a retired model, so local askbox will fail; re-run `ask setup` (or edit that file) and %s", m, envPath, fix))
		}
	}
	return out
}

// LoadAskboxEnv reads the askbox env file that an earlier `ask setup` wrote.
// Values are as written, with their quotes: Docker Compose reads a $ or a # in
// a key differently without them. Use EnvValue to read one.
// A missing file gives no variables. A file that cannot be read is an error,
// so the caller does not write a new one over the keys it holds.
func LoadAskboxEnv() (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(DataDir(), "askbox.env"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the saved askbox settings: %w", err)
	}
	return parseRawEnvFile(string(data)), nil
}

// EnvValue is the plain value of a raw env file value: without the comment
// behind it and without its quotes. A # inside the quotes is no comment.
func EnvValue(raw string) string {
	if v := unquote(raw); v != raw {
		return v
	}
	v, _, _ := strings.Cut(raw, " #")
	return unquote(strings.TrimSpace(v))
}

// DetectRepoSwarmConfig looks for RepoSwarm config in the current directory tree.
// Returns provider env vars if found.
func DetectRepoSwarmConfig() map[string]string {
	// Look for .reposwarm directory (up to 3 levels up)
	dirs := []string{
		".reposwarm",
		filepath.Join("..", ".reposwarm"),
		filepath.Join("..", "..", ".reposwarm"),
	}

	for _, d := range dirs {
		envPath := filepath.Join(d, "temporal", "worker.env")
		if data, err := os.ReadFile(envPath); err == nil {
			return parseEnvFile(string(data))
		}
	}

	// Also check home directory
	home, _ := os.UserHomeDir()
	envPath := filepath.Join(home, ".reposwarm", "temporal", "worker.env")
	if data, err := os.ReadFile(envPath); err == nil {
		return parseEnvFile(string(data))
	}

	return nil
}

func parseEnvFile(content string) map[string]string {
	vars := parseRawEnvFile(content)
	for key, val := range vars {
		vars[key] = unquote(val)
	}
	return vars
}

func unquote(val string) string {
	if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
		return val[1 : len(val)-1]
	}
	return val
}

func parseRawEnvFile(content string) map[string]string {
	vars := map[string]string{}
	for _, line := range splitLines(content) {
		line = trimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		eq := indexOf(line, '=')
		if eq > 0 {
			vars[line[:eq]] = line[eq+1:]
		}
	}
	return vars
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func trimSpace(s string) string {
	i, j := 0, len(s)
	for i < j && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r') {
		i++
	}
	for j > i && (s[j-1] == ' ' || s[j-1] == '\t' || s[j-1] == '\r') {
		j--
	}
	return s[i:j]
}

func indexOf(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}
