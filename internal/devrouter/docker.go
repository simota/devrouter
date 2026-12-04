package devrouter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

func CheckDocker() error {
	cmd := exec.Command("docker", "info")
	var stderr bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("docker info failed: %s", msg)
	}
	return nil
}

// NetworkExists reports whether a Docker network exists. Failures other than
// "not found" are returned as errors.
func NetworkExists(name string) (bool, error) {
	cmd := exec.Command("docker", "network", "inspect", name)
	var stderr bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if strings.Contains(strings.ToLower(msg), "not found") {
			return false, nil
		}
		return false, fmt.Errorf("docker network inspect failed: %s", msg)
	}
	return true, nil
}

// EnsureNetwork creates the shared devrouter network unless it exists.
func EnsureNetwork() error {
	exists, err := NetworkExists(DevrouterNetwork)
	if err != nil || exists {
		return err
	}
	return RunDocker("network", "create", DevrouterNetwork)
}

func ComposeUp(composePath string, build bool) error {
	args := []string{"compose", "-f", composePath, "up", "-d"}
	if build {
		args = append(args, "--build")
	}
	return RunDocker(args...)
}

func ComposeDown(composePath string) error {
	return RunDocker("compose", "-f", composePath, "down")
}

func ComposeBuildRestart(composePath string, service string) error {
	args := []string{"compose", "-f", composePath, "up", "-d", "--build", "--force-recreate"}
	if service != "" {
		args = append(args, service)
	}
	return RunDocker(args...)
}

func ComposeRestart(composePath string, service string) error {
	args := []string{"compose", "-f", composePath, "restart"}
	if service != "" {
		args = append(args, service)
	}
	return RunDocker(args...)
}

func ComposeLogs(composePath string, follow bool, service string) error {
	args := []string{"compose", "-f", composePath, "logs"}
	if follow {
		args = append(args, "-f")
	}
	if service != "" {
		args = append(args, service)
	}
	return RunDocker(args...)
}

// ContainerInfo is one entry of `docker compose ps -a --format json`.
type ContainerInfo struct {
	Name    string `json:"Name"`
	Service string `json:"Service"`
	State   string `json:"State"`
}

type psCacheEntry struct {
	containers []ContainerInfo
	timestamp  time.Time
}

var (
	psCache   = make(map[string]psCacheEntry)
	psCacheMu sync.Mutex
)

// GetComposeContainers returns every container of the stack, stopped ones
// included. Results are cached for two seconds per Compose file.
func GetComposeContainers(composePath string) ([]ContainerInfo, error) {
	return getComposeContainersContext(context.Background(), composePath)
}

func getComposeContainersContext(ctx context.Context, composePath string) ([]ContainerInfo, error) {
	psCacheMu.Lock()
	if entry, ok := psCache[composePath]; ok {
		// Cache for 2 seconds to avoid thundering herd on polling
		if time.Since(entry.timestamp) < 2*time.Second {
			psCacheMu.Unlock()
			return entry.containers, nil
		}
	}
	psCacheMu.Unlock()

	containers, err := readComposeContainersContext(ctx, composePath)
	if err != nil {
		return nil, err
	}

	psCacheMu.Lock()
	psCache[composePath] = psCacheEntry{
		containers: containers,
		timestamp:  time.Now(),
	}
	psCacheMu.Unlock()

	return containers, nil
}

// readComposeContainersContext bypasses the polling cache. Persisted registry
// updates must observe Docker after taking their registry snapshot.
func readComposeContainersContext(ctx context.Context, composePath string) ([]ContainerInfo, error) {
	// -a lists stopped containers too, so a stopped service reports "exited"
	// instead of looking as if it had no container.
	output, err := dockerOutputBytesContext(ctx, "compose", "-f", composePath, "ps", "-a", "--format", "json")
	if err != nil {
		return nil, err
	}

	var containers []ContainerInfo
	if len(bytes.TrimSpace(output)) > 0 {
		// docker compose ps --format json outputs one JSON object per line
		lines := bytes.Split(bytes.TrimSpace(output), []byte("\n"))
		for _, line := range lines {
			line = bytes.TrimSpace(line)
			if len(line) == 0 {
				continue
			}

			var entry ContainerInfo
			if err := json.Unmarshal(line, &entry); err != nil {
				continue
			}
			containers = append(containers, entry)
		}
	}

	return containers, nil
}

// Container states as reported to the UI. Other values are Docker's own
// lowercase container states ("exited", "created", "paused", "restarting",
// "dead", "removing").
const (
	ContainerStateRunning = "running"
	// ContainerStateUnknown is used when Docker reports a container without a state.
	ContainerStateUnknown = "unknown"
	// ContainerStateNotFound means the service has no container at all.
	ContainerStateNotFound = "not_found"
)

// ComposePs maps each Compose service that has a container to its container
// state (see ContainerStateRunning). Services without a container are absent.
func ComposePs(composePath string) (map[string]string, error) {
	return composePsContext(context.Background(), composePath)
}

func composePsContext(ctx context.Context, composePath string) (map[string]string, error) {
	containers, err := getComposeContainersContext(ctx, composePath)
	if err != nil {
		return nil, err
	}
	return composeContainerStates(containers), nil
}

func composePsFresh(composePath string) (map[string]string, error) {
	containers, err := readComposeContainersContext(context.Background(), composePath)
	if err != nil {
		return nil, err
	}
	return composeContainerStates(containers), nil
}

func composeContainerStates(containers []ContainerInfo) map[string]string {
	result := make(map[string]string)
	for _, entry := range containers {
		state := strings.ToLower(entry.State)
		if state == "" {
			state = ContainerStateUnknown
		}
		// A service with several containers is running if any of them is.
		if result[entry.Service] == ContainerStateRunning {
			continue
		}
		result[entry.Service] = state
	}

	return result
}

// anyContainerRunning reports whether a ComposePs result has a running service.
func anyContainerRunning(states map[string]string) bool {
	for _, state := range states {
		if state == ContainerStateRunning {
			return true
		}
	}
	return false
}

func ComposeExec(composePath string, service string, command []string, opts ExecOptions) error {
	args := []string{"compose", "-f", composePath, "exec"}
	if opts.User != "" {
		args = append(args, "-u", opts.User)
	}
	if opts.Workdir != "" {
		args = append(args, "-w", opts.Workdir)
	}
	args = append(args, service)
	args = append(args, command...)
	return RunDocker(args...)
}

func RunDocker(args ...string) error {
	return runCommand("docker", args, os.Stdout, os.Stderr)
}

func DockerOutput(args ...string) (string, error) {
	out, err := DockerOutputBytes(args...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func DockerOutputBytes(args ...string) ([]byte, error) {
	return dockerOutputBytesContext(context.Background(), args...)
}

func dockerOutputBytesContext(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	if ctx.Done() != nil {
		configureCommandCancellation(cmd)
		// A Docker plugin may inherit the output pipes. Bound I/O cleanup after
		// cancellation even if those pipes outlive the direct child process.
		cmd.WaitDelay = time.Second
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("docker %s failed: %s", strings.Join(args, " "), msg)
	}
	return stdout.Bytes(), nil
}

func runCommand(name string, args []string, stdout, stderr io.Writer) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}
