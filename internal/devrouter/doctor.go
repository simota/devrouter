package devrouter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type DoctorLevel string

const (
	DoctorOK    DoctorLevel = "ok"
	DoctorWarn  DoctorLevel = "warn"
	DoctorError DoctorLevel = "error"
)

type DoctorCheck struct {
	Level   DoctorLevel
	Name    string
	Message string
	Hint    string
}

type DoctorReport struct {
	Checks []DoctorCheck
}

type DoctorOptions struct {
	ConfigPath  string
	ComposePath string
}

func (r DoctorReport) HasErrors() bool {
	for _, check := range r.Checks {
		if check.Level == DoctorError {
			return true
		}
	}
	return false
}

func Doctor(repoPath string, opts DoctorOptions) (DoctorReport, error) {
	repoPath = resolveRepoPath(repoPath)
	report := DoctorReport{Checks: []DoctorCheck{}}

	if err := CheckDocker(); err != nil {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorError,
			Name:    "docker",
			Message: err.Error(),
			Hint:    "docker/colima を起動してください",
		})
		return report, nil
	}
	report.Checks = append(report.Checks, DoctorCheck{
		Level:   DoctorOK,
		Name:    "docker",
		Message: "docker info OK",
	})

	networkExists, err := NetworkExists(DevrouterNetwork)
	if err != nil {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorError,
			Name:    "network",
			Message: err.Error(),
			Hint:    "devrouter daemon up を実行してください",
		})
	} else if networkExists {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorOK,
			Name:    "network",
			Message: fmt.Sprintf("%s exists", DevrouterNetwork),
		})
	} else {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorWarn,
			Name:    "network",
			Message: fmt.Sprintf("%s not found", DevrouterNetwork),
			Hint:    "devrouter daemon up を実行してください",
		})
	}

	traefikRunning, err := TraefikRunning()
	if err != nil {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorError,
			Name:    "traefik",
			Message: err.Error(),
		})
	} else if traefikRunning {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorOK,
			Name:    "traefik",
			Message: "running",
		})
	} else {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorWarn,
			Name:    "traefik",
			Message: "not running",
			Hint:    "devrouter daemon up を実行してください",
		})
	}

	// The steps below mirror Up, so a configuration doctor accepts is one up
	// accepts. Each failing step is reported; later steps run when they can.
	cfg, configPath, err := LoadConfig(repoPath, opts.ConfigPath)
	if err != nil {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorError,
			Name:    "config",
			Message: err.Error(),
		})
		return report, nil
	}
	if configPath == "" {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorWarn,
			Name:    "config",
			Message: "devrouter.yaml not found",
			Hint:    "devrouter init で生成できます",
		})
	} else {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorOK,
			Name:    "config",
			Message: configPath,
		})
	}
	if cfg.TLS.Enabled {
		normalizedTLS, err := NormalizeTLSConfig(cfg.TLS)
		if err != nil {
			// up refuses to start with this TLS configuration.
			report.Checks = append(report.Checks, DoctorCheck{
				Level:   DoctorError,
				Name:    "tls",
				Message: err.Error(),
				Hint:    "mkcert で証明書を作成し、devrouter.yaml の tls.certFile/keyFile を設定してください (相対パスは devrouter.yaml のあるディレクトリが基準です)",
			})
		} else {
			report.Checks = append(report.Checks, DoctorCheck{
				Level:   DoctorOK,
				Name:    "tls",
				Message: fmt.Sprintf("enabled (%s)", normalizedTLS.CertFile),
			})
		}
	}

	composePath, err := resolveStackComposePath(repoPath, cfg, opts.ComposePath)
	if err != nil {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorError,
			Name:    "compose",
			Message: err.Error(),
		})
		return report, nil
	}
	checkName := "discover"
	if composePath != "" {
		checkName = "compose"
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorOK,
			Name:    checkName,
			Message: composePath,
		})
	}
	stack, warnings, err := loadStackSpec(repoPath, cfg, composePath)
	if err != nil {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorError,
			Name:    checkName,
			Message: err.Error(),
		})
		return report, nil
	}
	for _, warning := range warnings {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorWarn,
			Name:    checkName,
			Message: warning,
		})
	}
	if composePath == "" {
		report.Checks = append(report.Checks, DoctorCheck{
			Level:   DoctorOK,
			Name:    checkName,
			Message: fmt.Sprintf("%d services", len(stack.Services)),
		})
	}

	return report, nil
}

func resolveRepoPath(repoPath string) string {
	if repoPath == "" {
		repoPath = "."
	}
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return repoPath
	}
	info, err := os.Stat(abs)
	if err != nil {
		return abs
	}
	if !info.IsDir() {
		return filepath.Dir(abs)
	}
	return abs
}

func TraefikRunning() (bool, error) {
	// ancestor needs the tag: a bare "traefik" only matches traefik:latest, never the image the daemon runs.
	output, err := DockerOutput("ps", "--filter", "ancestor="+traefikImage, "--format", "{{.Names}}")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(output) != "", nil
}
