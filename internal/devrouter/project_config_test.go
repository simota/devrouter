package devrouter

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// chdir changes the working directory for one test. Go 1.20 (the minimum
// supported version) has no testing.T.Chdir, and no test here runs in parallel.
func chdir(t *testing.T, dir string) {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Fatal(err)
		}
	})
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// tlsRepo creates a repository whose devrouter.yaml refers to certificates by
// paths relative to the configuration file.
func tlsRepo(t *testing.T, h *registryHarness) string {
	t.Helper()
	repo := h.repo(t, "tls-repo")
	writeTestFile(t, filepath.Join(repo, "certs", "dev.pem"), "cert")
	writeTestFile(t, filepath.Join(repo, "certs", "dev-key.pem"), "key")
	writeTestFile(t, filepath.Join(repo, "devrouter.yaml"), strings.Join([]string{
		"compose: compose.yaml",
		"tls:",
		"  enabled: true",
		"  certFile: certs/dev.pem",
		"  keyFile: certs/dev-key.pem",
		"",
	}, "\n"))
	return repo
}

func TestUpResolvesTLSPathsAgainstConfigFile(t *testing.T) {
	h := newRegistryHarness(t)
	repo := tlsRepo(t, h)
	// Run from an unrelated directory: the result must not depend on it.
	chdir(t, t.TempDir())

	record, _, err := Up(repo, UpOptions{AutoDaemon: true})
	if err != nil {
		t.Fatalf("up from another directory: %v", err)
	}
	if got := record.Services[0].URL; !strings.HasPrefix(got, "https://") {
		t.Errorf("service URL = %q, want https", got)
	}
	daemonCompose, err := DaemonComposePath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(daemonCompose)
	if err != nil {
		t.Fatal(err)
	}
	wantMount := filepath.Join(repo, "certs", "dev.pem") + ":" + traefikTLSCertPath
	if !strings.Contains(string(data), wantMount) {
		t.Errorf("daemon compose does not mount %s:\n%s", wantMount, data)
	}
}

func TestDoctorResolvesTLSPathsAgainstConfigFile(t *testing.T) {
	h := newRegistryHarness(t)
	repo := tlsRepo(t, h)
	chdir(t, t.TempDir())

	report, err := Doctor(repo, DoctorOptions{})
	if err != nil {
		t.Fatal(err)
	}
	check := findDoctorCheck(t, report, "tls")
	if check.Level != DoctorOK {
		t.Errorf("tls check = %+v, want ok", check)
	}
}

func findDoctorCheck(t *testing.T, report DoctorReport, name string) DoctorCheck {
	t.Helper()
	for _, check := range report.Checks {
		if check.Name == name {
			return check
		}
	}
	t.Fatalf("doctor report has no %q check: %+v", name, report.Checks)
	return DoctorCheck{}
}

func TestDoctorReportsTLSErrorThatUpRejects(t *testing.T) {
	h := newRegistryHarness(t)
	repo := tlsRepo(t, h)
	if err := os.Remove(filepath.Join(repo, "certs", "dev.pem")); err != nil {
		t.Fatal(err)
	}

	if _, _, err := Up(repo, UpOptions{}); err == nil {
		t.Fatal("up accepted a missing certificate")
	}
	report, err := Doctor(repo, DoctorOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if check := findDoctorCheck(t, report, "tls"); check.Level != DoctorError {
		t.Errorf("tls check = %+v, want error", check)
	}
	if !report.HasErrors() {
		t.Error("doctor reports no errors for a configuration up rejects")
	}
}

func TestLoadConfigResolvesValues(t *testing.T) {
	// LoadConfig resolves relative paths against the working directory, which
	// os.Getwd reports without symlinks (macOS: /var -> /private/var).
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	configDir := filepath.Join(repo, "config")
	writeTestFile(t, filepath.Join(configDir, "custom.yaml"), strings.Join([]string{
		"tls:",
		"  enabled: true",
		"  certFile: ../certs/dev.pem",
		"  keyFile: ~/certs/dev-key.pem",
		"watch:",
		"  enabled: true",
		"  debounce: 250ms",
		"  rules:",
		"    - pattern: \"apps/web/**/*.ts\"",
		"      action: restart",
		"    - pattern: \"*.md\"",
		"      action: ignore",
		"",
	}, "\n"))
	chdir(t, repo)

	cfg, configPath, err := LoadConfig(repo, filepath.Join("config", "custom.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(configDir, "custom.yaml"); configPath != want {
		t.Errorf("config path = %q, want %q", configPath, want)
	}
	if want := filepath.Join(repo, "certs", "dev.pem"); cfg.TLS.CertFile != want {
		t.Errorf("certFile = %q, want %q", cfg.TLS.CertFile, want)
	}
	if want := "~/certs/dev-key.pem"; cfg.TLS.KeyFile != want {
		t.Errorf("keyFile = %q, want %q (expanded by NormalizeTLSConfig)", cfg.TLS.KeyFile, want)
	}
	wantWatch := WatchConfig{
		Enabled:  true,
		Debounce: 250 * time.Millisecond,
		Rules: []WatchRule{
			{Pattern: "apps/web/**/*.ts", Action: watchActionRestart},
			{Pattern: "*.md", Action: watchActionIgnore},
		},
	}
	if !reflect.DeepEqual(cfg.Watch, wantWatch) {
		t.Errorf("watch = %+v, want %+v", cfg.Watch, wantWatch)
	}
}

func TestLoadConfigRejectsInvalidWatch(t *testing.T) {
	tests := map[string]string{
		"integer debounce":  "watch:\n  debounce: 500\n",
		"unparsable":        "watch:\n  debounce: soon\n",
		"negative debounce": "watch:\n  debounce: -1s\n",
		"unknown action":    "watch:\n  rules:\n    - pattern: '*.go'\n      action: reload\n",
		"missing action":    "watch:\n  rules:\n    - pattern: '*.go'\n",
		"missing pattern":   "watch:\n  rules:\n    - action: restart\n",
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			writeTestFile(t, filepath.Join(repo, "devrouter.yaml"), content)
			_, _, err := LoadConfig(repo, "")
			if err == nil {
				t.Fatal("invalid watch configuration accepted")
			}
			if !strings.Contains(err.Error(), filepath.Join(repo, "devrouter.yaml")) {
				t.Errorf("error does not name the file: %v", err)
			}
		})
	}
}

func TestUpRecordsConfigPath(t *testing.T) {
	h := newRegistryHarness(t)
	repo := h.repo(t, "config-path")
	custom := filepath.Join(repo, "ops", "devrouter.local.yaml")
	writeTestFile(t, custom, "stack: custom\n")

	record, _, err := Up(repo, UpOptions{ConfigPath: custom, ComposePath: "compose.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	if record.ConfigPath != custom {
		t.Errorf("record config path = %q, want %q", record.ConfigPath, custom)
	}
	reg, err := LoadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := FindStack(reg, record.ID)
	if !ok || stored.ConfigPath != custom {
		t.Errorf("registry entry = %+v, want config path %q", stored, custom)
	}

	defaults, _, err := Up(h.repo(t, "defaults"), UpOptions{ComposePath: "compose.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	if defaults.ConfigPath != "" {
		t.Errorf("stack without devrouter.yaml recorded config path %q", defaults.ConfigPath)
	}
}
