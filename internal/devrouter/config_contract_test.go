package devrouter

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestUnknownConfigKeys(t *testing.T) {
	valid := "stack: s\ndomain: localtest.me\ntls:\n  enabled: true\n  certFile: a.pem\n" +
		"overrides:\n  apps/web:\n    port: 3000\n    healthcheck:\n      endpoint: /health\n      status: [200]\n" +
		"watch:\n  rules:\n    - pattern: '*.go'\n      action: restart\n"
	if keys := unknownConfigKeys([]byte(valid)); len(keys) != 0 {
		t.Errorf("valid config reported unknown keys: %v", keys)
	}
	typos := "stack: s\ntls:\n  certfile: a.pem\noverrides:\n  apps/web:\n    healthCheck:\n      endpoint: /\n"
	keys := unknownConfigKeys([]byte(typos))
	if len(keys) != 2 || !strings.Contains(keys[0], `"certfile"`) || !strings.Contains(keys[1], `"healthCheck"`) {
		t.Errorf("unknownConfigKeys(typos) = %v, want certfile and healthCheck", keys)
	}
}

func TestUpAndDoctorReportUnknownConfigKeys(t *testing.T) {
	h := newRegistryHarness(t)
	repo := h.repo(t, "typo")
	writeTestFile(t, filepath.Join(repo, "devrouter.yaml"), "compose: compose.yaml\ndomian: example.test\n")

	_, warnings, err := Up(repo, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) == 0 || !strings.Contains(warnings[0], `"domian"`) {
		t.Errorf("up warnings = %v, want the unknown key domian", warnings)
	}
	report, err := Doctor(repo, DoctorOptions{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, check := range report.Checks {
		if check.Name == "config" && check.Level == DoctorWarn && strings.Contains(check.Message, `"domian"`) {
			found = true
		}
	}
	if !found {
		t.Errorf("doctor does not warn about the unknown key: %+v", report.Checks)
	}
}

// Up and Doctor resolve a repository with the same steps. Doctor must report
// an error exactly when up refuses the configuration.
func TestUpAndDoctorAgreeOnConfiguration(t *testing.T) {
	configChecks := map[string]bool{"config": true, "tls": true, "compose": true, "discover": true}
	cases := map[string]map[string]string{
		"valid compose":       {"devrouter.yaml": "compose: compose.yaml\n"},
		"invalid yaml":        {"devrouter.yaml": "compose: [\n"},
		"invalid watch":       {"devrouter.yaml": "compose: compose.yaml\nwatch:\n  rules:\n    - pattern: '*.go'\n      action: reload\n"},
		"missing compose":     {"devrouter.yaml": "compose: missing.yaml\n"},
		"invalid compose":     {"devrouter.yaml": "compose: broken.yaml\n", "broken.yaml": "services: [\n"},
		"missing certificate": {"devrouter.yaml": "compose: compose.yaml\ntls:\n  enabled: true\n  certFile: none.pem\n  keyFile: none-key.pem\n"},
		"discovered workspace": {
			"package.json":          `{"name":"root","workspaces":["apps/*"]}`,
			"apps/web/package.json": `{"name":"web","scripts":{"dev":"vite --port 3000"}}`,
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			h := newRegistryHarness(t)
			repo := h.repo(t, "parity")
			for path, content := range files {
				writeTestFile(t, filepath.Join(repo, path), content)
			}
			_, _, upErr := Up(repo, UpOptions{})
			report, err := Doctor(repo, DoctorOptions{})
			if err != nil {
				t.Fatal(err)
			}
			var doctorErrors []DoctorCheck
			for _, check := range report.Checks {
				if configChecks[check.Name] && check.Level == DoctorError {
					doctorErrors = append(doctorErrors, check)
				}
			}
			if (upErr != nil) != (len(doctorErrors) > 0) {
				t.Errorf("up error = %v, doctor errors = %+v: doctor must report an error exactly when up fails", upErr, doctorErrors)
			}
		})
	}
}

var fencedYAMLRe = regexp.MustCompile("(?ms)^\\s*```yaml\\n(.*?)^\\s*```")

// placeholderRe matches the <...> placeholders of prompts/generate-config.md.
var placeholderRe = regexp.MustCompile(`<[a-z-]+>`)

func documentedYAML(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", path))
	if err != nil {
		t.Fatal(err)
	}
	var blocks []string
	for _, m := range fencedYAMLRe.FindAllStringSubmatch(string(data), -1) {
		block := placeholderRe.ReplaceAllStringFunc(m[1], func(p string) string {
			switch p {
			case "<port>":
				return "3000"
			case "<stack>":
				return "mystack"
			default:
				return "x"
			}
		})
		blocks = append(blocks, block)
	}
	if len(blocks) == 0 {
		t.Fatalf("%s has no yaml examples", path)
	}
	return blocks
}

// The devrouter.yaml and Compose examples in the documentation are what users
// and AI assistants copy. Each must use only keys devrouter reads, and each
// Compose example must route every enabled service without warnings.
func TestDocumentedConfigExamples(t *testing.T) {
	for _, doc := range []string{"README.md", "prompts/generate-config.md"} {
		for i, block := range documentedYAML(t, doc) {
			var top map[string]any
			if err := yaml.Unmarshal([]byte(block), &top); err != nil {
				t.Errorf("%s example %d is not valid YAML: %v\n%s", doc, i, err, block)
				continue
			}
			if _, isCompose := top["services"]; isCompose {
				dir := t.TempDir()
				path := filepath.Join(dir, "compose.yaml")
				writeTestFile(t, path, block)
				cfg := DefaultConfig()
				cfg.Stack = "mystack"
				_, warnings, err := LoadStackFromCompose(dir, cfg, path)
				if err != nil || len(warnings) != 0 {
					t.Errorf("%s Compose example %d: err=%v warnings=%v\n%s", doc, i, err, warnings, block)
				}
				continue
			}
			if keys := unknownConfigKeys([]byte(block)); len(keys) != 0 {
				t.Errorf("%s devrouter.yaml example %d uses keys devrouter ignores: %v\n%s", doc, i, keys, block)
			}
			var cfg Config
			if err := yaml.Unmarshal([]byte(block), &cfg); err != nil {
				t.Errorf("%s devrouter.yaml example %d: %v", doc, i, err)
			} else if err := cfg.Watch.Validate(); err != nil {
				t.Errorf("%s devrouter.yaml example %d: watch: %v", doc, i, err)
			}
		}
	}
}
