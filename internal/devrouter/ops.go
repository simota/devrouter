package devrouter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"
)

type UpOptions struct {
	ConfigPath  string
	ComposePath string
	Domain      string
	AutoDaemon  bool
	Build       bool
}

type DownOptions struct {
	Target string
}

type LogsOptions struct {
	Follow bool
}

func Up(repoPath string, opts UpOptions) (StackRecord, []string, error) {
	repoPath, err := resolveRepoDir(repoPath)
	if err != nil {
		return StackRecord{}, nil, err
	}
	// doctor runs the same resolution steps; keep the two in step.
	cfg, configPath, err := LoadConfig(repoPath, opts.ConfigPath)
	if err != nil {
		return StackRecord{}, nil, err
	}
	if opts.Domain != "" {
		cfg.Domain = opts.Domain
	}
	cfg.TLS, err = NormalizeTLSConfig(cfg.TLS)
	if err != nil {
		return StackRecord{}, nil, err
	}
	scheme := SchemeForTLS(cfg.TLS)
	composePath, err := resolveStackComposePath(repoPath, cfg, opts.ComposePath)
	if err != nil {
		return StackRecord{}, nil, err
	}
	stack, warnings, err := loadStackSpec(repoPath, cfg, composePath)
	if err != nil {
		return StackRecord{}, nil, err
	}
	warnings = append(ConfigWarnings(configPath), warnings...)
	source := "compose"
	if composePath == "" {
		source = "generated"
		composePath, err = WriteCompose(stack, cfg.TLS)
		if err != nil {
			return StackRecord{}, nil, err
		}
	}
	revision, err := newStackRevision()
	if err != nil {
		return StackRecord{}, nil, err
	}
	if err := CheckDocker(); err != nil {
		return StackRecord{}, nil, err
	}
	if opts.AutoDaemon {
		if err := DaemonUp(DaemonOptions{TLS: cfg.TLS}); err != nil {
			return StackRecord{}, nil, err
		}
	} else {
		if err := EnsureNetwork(); err != nil {
			return StackRecord{}, nil, err
		}
	}
	reg, err := LoadRegistry()
	if err != nil {
		return StackRecord{}, nil, err
	}
	if existing, ok := FindStackByRepoPath(reg, repoPath); ok && existing.ID != stack.ID {
		if err := ComposeDown(existing.ComposeFilePath); err != nil {
			return StackRecord{}, nil, err
		}
	}
	if err := ComposeUp(composePath, opts.Build); err != nil {
		return StackRecord{}, nil, err
	}
	record := StackRecordFromSpec(stack, composePath, source, scheme)
	record.Revision = revision
	record.ConfigPath = configPath
	if err := updateRegistry(func(current *Registry) (bool, error) {
		*current = UpsertStack(*current, record)
		return true, nil
	}); err != nil {
		return StackRecord{}, nil, err
	}

	// Record stack up event
	serviceNames := make([]string, 0, len(record.Services))
	for _, svc := range record.Services {
		serviceNames = append(serviceNames, svc.Name)
	}
	_ = RecordStackUp(record.ID, record.Name, serviceNames)

	return record, warnings, nil
}

// resolveStackComposePath returns the absolute Compose file that defines the
// stack's services, or "" when they are discovered from workspaces and a
// Compose file is generated. override (the --compose flag) wins over the
// configuration's compose field; relative paths are relative to repoPath.
func resolveStackComposePath(repoPath string, cfg Config, override string) (string, error) {
	composePath := override
	if composePath == "" {
		composePath = cfg.Compose
	}
	if composePath == "" {
		return "", nil
	}
	if !filepath.IsAbs(composePath) {
		composePath = filepath.Join(repoPath, composePath)
	}
	composePath = filepath.Clean(composePath)
	if _, err := os.Stat(composePath); err != nil {
		return "", err
	}
	return composePath, nil
}

// loadStackSpec builds the stack from composePath, or from the repository's
// workspaces when composePath is "". Warnings describe Compose services that
// will not be routed as expected.
func loadStackSpec(repoPath string, cfg Config, composePath string) (StackSpec, []string, error) {
	if composePath != "" {
		return LoadStackFromCompose(repoPath, cfg, composePath)
	}
	stack, err := DiscoverStack(repoPath, cfg)
	return stack, nil, err
}

func Down(opts DownOptions) (StackRecord, error) {
	reg, err := LoadRegistry()
	if err != nil {
		return StackRecord{}, err
	}
	stack, err := resolveStack(reg, opts.Target)
	if err != nil {
		return StackRecord{}, err
	}

	// Parse upSince for duration calculation
	var upSince time.Time
	if stack.LastUpAt != "" {
		upSince, _ = time.Parse(time.RFC3339, stack.LastUpAt)
	}

	if err := ComposeDown(stack.ComposeFilePath); err != nil {
		return StackRecord{}, err
	}
	if err := updateRegistry(func(current *Registry) (bool, error) {
		for _, latest := range current.Stacks {
			if latest.ID != stack.ID && latest.RepoPath != stack.RepoPath {
				continue
			}
			// A background sync may change only LastDownAt while Docker stops.
			// Any other change means this operation observed an older stack.
			observed := stack
			latest.LastDownAt = ""
			observed.LastDownAt = ""
			if !reflect.DeepEqual(latest, observed) {
				return false, fmt.Errorf("stack %s changed while stopping containers; its registry entry was preserved", stack.ID)
			}
			var removed bool
			*current, removed = RemoveStack(*current, stack.ID)
			return removed, nil
		}
		return false, nil
	}); err != nil {
		return StackRecord{}, err
	}

	// Record stack down event
	_ = RecordStackDown(stack.ID, stack.Name, upSince)

	return stack, nil
}

// Restart triggers recorded in the history.
const (
	RestartTriggerManual     = "manual"
	RestartTriggerFileChange = "file-change"
)

type RestartOptions struct {
	// Service is a service name; "" restarts every service of the stack.
	Service string
	// Build rebuilds images and recreates the containers.
	Build   bool
	Trigger string
}

// Restart restarts services of a registered stack and records the restart in
// the history. The Web UI and the file watcher both restart through here.
func Restart(stack StackRecord, opts RestartOptions) error {
	composeService := ""
	historyService := "*" // the history's marker for "all services"
	if opts.Service != "" {
		service, ok := FindService(stack, opts.Service)
		if !ok {
			return fmt.Errorf("service not found: %s", opts.Service)
		}
		if service.ComposeService == "" {
			// An empty name would make Compose restart every service.
			return fmt.Errorf("service %s has no compose service name", service.Name)
		}
		composeService = service.ComposeService
		historyService = service.Name
	}
	var err error
	if opts.Build {
		err = ComposeBuildRestart(stack.ComposeFilePath, composeService)
	} else {
		err = ComposeRestart(stack.ComposeFilePath, composeService)
	}
	if err != nil {
		return err
	}
	// History is best effort, as for up and down: the restart itself succeeded.
	_ = RecordServiceRestart(stack.ID, stack.Name, historyService, opts.Trigger)
	return nil
}

func List() (Registry, error) {
	return LoadRegistry()
}

func Logs(target string, opts LogsOptions) error {
	reg, err := LoadRegistry()
	if err != nil {
		return err
	}
	stackName, serviceName := splitTarget(target)
	stack, err := resolveStack(reg, stackName)
	if err != nil {
		return err
	}
	serviceKey := ""
	if serviceName != "" {
		service, ok := FindService(stack, serviceName)
		if !ok {
			return fmt.Errorf("service not found: %s", serviceName)
		}
		serviceKey = service.ComposeService
	}
	return ComposeLogs(stack.ComposeFilePath, opts.Follow, serviceKey)
}

func Open(target string) (string, error) {
	reg, err := LoadRegistry()
	if err != nil {
		return "", err
	}
	stackName, serviceName := splitTarget(target)
	if serviceName == "" {
		return "", errors.New("service name is required (use <stack>/<service>)")
	}
	stack, err := resolveStack(reg, stackName)
	if err != nil {
		return "", err
	}
	service, ok := FindService(stack, serviceName)
	if !ok {
		return "", fmt.Errorf("service not found: %s", serviceName)
	}
	if service.Kind == ServiceKindWorker {
		return "", fmt.Errorf("service %s is a worker and has no URL", serviceName)
	}
	return service.URL, nil
}

func OpenURL(url string) error {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
		args = []string{url}
	case "linux":
		cmd = "xdg-open"
		args = []string{url}
	default:
		return fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}
	return runCommand(cmd, args, os.Stdout, os.Stderr)
}

func Exec(target string, command []string, opts ExecOptions) error {
	reg, err := LoadRegistry()
	if err != nil {
		return err
	}
	stackName, serviceName := splitTarget(target)
	if serviceName == "" {
		return errors.New("service name is required (use <stack>/<service>)")
	}
	stack, err := resolveStack(reg, stackName)
	if err != nil {
		return err
	}
	service, ok := FindService(stack, serviceName)
	if !ok {
		return fmt.Errorf("service not found: %s", serviceName)
	}
	if len(command) == 0 {
		return errors.New("command is required after --")
	}
	return ComposeExec(stack.ComposeFilePath, service.ComposeService, command, opts)
}

func resolveStack(reg Registry, target string) (StackRecord, error) {
	if target == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return StackRecord{}, err
		}
		target = cwd
	}
	if info, err := os.Stat(target); err == nil {
		repoPath := target
		if !info.IsDir() {
			repoPath = filepath.Dir(target)
		}
		repoPath, err = filepath.Abs(repoPath)
		if err != nil {
			return StackRecord{}, err
		}
		if stack, ok := FindStackByRepoPath(reg, repoPath); ok {
			return stack, nil
		}
		return StackRecord{}, fmt.Errorf("stack not found for repo path: %s", repoPath)
	}
	if stack, ok := FindStack(reg, target); ok {
		return stack, nil
	}
	return StackRecord{}, fmt.Errorf("stack not found: %s", target)
}

func splitTarget(input string) (string, string) {
	if input == "" {
		return "", ""
	}
	parts := strings.SplitN(input, "/", 2)
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], parts[1]
}
