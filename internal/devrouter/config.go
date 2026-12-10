package devrouter

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"gopkg.in/yaml.v3"
)

const DefaultDomain = "localtest.me"

func DefaultConfig() Config {
	return Config{
		Domain: DefaultDomain,
		TLS:    TLSConfig{},
		Defaults: DefaultsConfig{
			Env: map[string]string{
				"HOST": "0.0.0.0",
			},
		},
		Overrides: map[string]ServiceConfigDiff{},
	}
}

// LoadConfig reads the devrouter.yaml for a repository and returns it with
// every value in the form its consumers use. It is the only place that
// interprets the file, so `up`, `doctor`, `daemon up` and the Web UI agree:
//
//   - configPath defaults to <repoPath>/devrouter.yaml; a missing default file
//     yields DefaultConfig() and an empty path.
//   - The returned path is absolute.
//   - Relative tls.certFile/keyFile are resolved against the directory of the
//     configuration file, never against the process working directory.
//   - The watch section is validated (see WatchConfig.Validate).
//   - The file is decoded over DefaultConfig(), so omitted keys keep their
//     defaults: defaults.env always contains HOST unless the file sets it, and
//     an empty domain or `env: null` falls back to the default.
//
// Every Config that DiscoverStack or LoadStackFromCompose receives comes from
// here or from DefaultConfig(), so those functions do not re-apply defaults.
func LoadConfig(repoPath, configPath string) (Config, string, error) {
	defaultCfg := DefaultConfig()
	if configPath == "" {
		candidate := filepath.Join(repoPath, "devrouter.yaml")
		info, err := os.Stat(candidate)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return defaultCfg, "", nil
			}
			return Config{}, "", err
		}
		if info.IsDir() {
			return Config{}, "", errors.New("devrouter.yaml is a directory")
		}
		configPath = candidate
	}
	configPath, err := filepath.Abs(configPath)
	if err != nil {
		return Config{}, "", err
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return Config{}, configPath, err
	}
	cfg := DefaultConfig()
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, configPath, fmt.Errorf("%s: %w", configPath, err)
	}
	if err := cfg.Watch.Validate(); err != nil {
		return Config{}, configPath, fmt.Errorf("%s: watch: %w", configPath, err)
	}
	cfg.Overrides = normalizeOverrides(cfg.Overrides)
	cfg.TLS = resolveTLSPaths(filepath.Dir(configPath), cfg.TLS)
	if cfg.Domain == "" {
		cfg.Domain = defaultCfg.Domain
	}
	if cfg.Defaults.Env == nil {
		cfg.Defaults.Env = defaultCfg.Defaults.Env
	}
	return cfg, configPath, nil
}

var unknownFieldRe = regexp.MustCompile(`line (\d+): field (\S+) not found in type devrouter\.(\w+)`)

// unknownConfigKeys lists the keys of a devrouter.yaml that no Config field
// reads. LoadConfig ignores them so that older files keep working; up and
// doctor report them because a misspelled key otherwise has no effect.
func unknownConfigKeys(data []byte) []string {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var cfg Config
	err := decoder.Decode(&cfg)
	var typeErr *yaml.TypeError
	if !errors.As(err, &typeErr) {
		return nil
	}
	keys := []string{}
	for _, message := range typeErr.Errors {
		if m := unknownFieldRe.FindStringSubmatch(message); m != nil {
			keys = append(keys, fmt.Sprintf("line %s: unknown key %q (in %s)", m[1], m[2], m[3]))
		}
	}
	return keys
}

// ConfigWarnings describes the keys of the devrouter.yaml at configPath that
// have no effect. It returns nil for an empty or unreadable path.
func ConfigWarnings(configPath string) []string {
	if configPath == "" {
		return nil
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil
	}
	return unknownConfigKeys(data)
}

// LoadStackConfig reads the configuration a registered stack was started with.
func LoadStackConfig(stack StackRecord) (Config, error) {
	cfg, _, err := LoadConfig(stack.RepoPath, stack.ConfigPath)
	return cfg, err
}

// resolveTLSPaths makes relative certificate paths absolute against baseDir.
// "~" and "~/..." are left for NormalizeTLSConfig to expand to the home
// directory; any other path not starting with "/" (including "~user/...") is
// relative.
func resolveTLSPaths(baseDir string, cfg TLSConfig) TLSConfig {
	resolve := func(path string) string {
		if path == "" || filepath.IsAbs(path) || isHomeRelative(path) {
			return path
		}
		return filepath.Join(baseDir, path)
	}
	cfg.CertFile = resolve(cfg.CertFile)
	cfg.KeyFile = resolve(cfg.KeyFile)
	return cfg
}

func normalizeOverrides(input map[string]ServiceConfigDiff) map[string]ServiceConfigDiff {
	if input == nil {
		return map[string]ServiceConfigDiff{}
	}
	out := make(map[string]ServiceConfigDiff, len(input))
	for key, value := range input {
		out[NormalizeRelPath(key)] = value
	}
	return out
}
