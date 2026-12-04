package devrouter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const DevrouterNetwork = "devrouter_net"

// TODO: make the image configurable if needed.
const defaultNodeImage = "node:20"

const defaultEntrypoint = "web"
const defaultTLSEntrypoint = "websecure"

const defaultTraefikServicePortLabel = "traefik.http.services.%s.loadbalancer.server.port=%d"
const defaultTraefikRouterRuleLabel = "traefik.http.routers.%s.rule=Host(`%s`)"
const defaultTraefikRouterEntryLabel = "traefik.http.routers.%s.entrypoints=%s"
const defaultTraefikEnableLabel = "traefik.enable=true"
const defaultTraefikNetworkLabel = "traefik.docker.network=" + DevrouterNetwork

// ComposeFile is the subset of the Compose file format that devrouter
// generates for stacks and for the Traefik daemon. It has no top-level
// version: Docker Compose v2 ignores it and warns that it is obsolete.
type ComposeFile struct {
	Services map[string]ComposeService `yaml:"services"`
	Networks map[string]ComposeNetwork `yaml:"networks"`
}

type ComposeService struct {
	Image       string            `yaml:"image"`
	WorkingDir  string            `yaml:"working_dir,omitempty"`
	Command     []string          `yaml:"command,omitempty"`
	Volumes     []string          `yaml:"volumes,omitempty"`
	Ports       []string          `yaml:"ports,omitempty"`
	Environment map[string]string `yaml:"environment,omitempty"`
	Labels      []string          `yaml:"labels,omitempty"`
	Networks    []string          `yaml:"networks,omitempty"`
}

type ComposeNetwork struct {
	External bool `yaml:"external"`
}

func WriteCompose(stack StackSpec, tls TLSConfig) (string, error) {
	composePath, err := StackComposePath(stack.ID)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(composePath), 0o755); err != nil {
		return "", err
	}

	services := make(map[string]ComposeService, len(stack.Services))
	entrypoint := defaultEntrypoint
	if tls.Enabled {
		entrypoint = defaultTLSEntrypoint
	}
	for _, svc := range stack.Services {
		command := buildCommand(svc.Command)
		serviceLabels := buildTraefikLabels(svc, entrypoint, tls.Enabled)
		workDir := filepath.ToSlash(filepath.Join("/repo", svc.WorkspacePath))
		services[svc.ComposeService] = ComposeService{
			Image:       defaultNodeImage,
			WorkingDir:  workDir,
			Command:     command,
			Volumes:     []string{fmt.Sprintf("%s:/repo", stack.RepoPath)},
			Environment: svc.Env,
			Labels:      serviceLabels,
			Networks:    []string{DevrouterNetwork},
		}
	}

	compose := ComposeFile{
		Services: services,
		Networks: map[string]ComposeNetwork{
			DevrouterNetwork: {External: true},
		},
	}

	payload, err := yaml.Marshal(&compose)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(composePath, payload, 0o644); err != nil {
		return "", err
	}
	return composePath, nil
}

func buildCommand(command string) []string {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		trimmed = "pnpm dev"
	}
	if strings.Contains(trimmed, "pnpm") {
		trimmed = "corepack enable && " + trimmed
	}
	return []string{"sh", "-lc", trimmed}
}

// buildTraefikLabels generates Traefik labels for a service.
func buildTraefikLabels(svc ServiceSpec, entrypoint string, tlsEnabled bool) []string {
	labels := []string{
		defaultTraefikEnableLabel,
		defaultTraefikNetworkLabel,
	}
	return append(labels, buildRouterLabels(svc.ComposeService, svc.Host, svc.Port, entrypoint, tlsEnabled)...)
}

// buildRouterLabels generates Traefik router and service labels for a single port.
func buildRouterLabels(routerName, host string, port int, entrypoint string, tlsEnabled bool) []string {
	labels := []string{
		fmt.Sprintf(defaultTraefikRouterRuleLabel, routerName, host),
		fmt.Sprintf(defaultTraefikRouterEntryLabel, routerName, entrypoint),
		fmt.Sprintf(defaultTraefikServicePortLabel, routerName, port),
		fmt.Sprintf("traefik.http.routers.%s.service=%s", routerName, routerName),
	}
	if tlsEnabled {
		labels = append(labels, fmt.Sprintf("traefik.http.routers.%s.tls=true", routerName))
	}
	return labels
}
