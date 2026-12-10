package devrouter

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ContainerStats struct {
	Name        string  `json:"name"`
	Service     string  `json:"service"` // Compose service key
	CPUPercent  float64 `json:"cpuPercent"`
	MemoryUsage int64   `json:"memoryUsage"` // bytes
	MemoryLimit int64   `json:"memoryLimit"` // bytes
	MemPercent  float64 `json:"memPercent"`
	NetIO       string  `json:"netIO"`
	BlockIO     string  `json:"blockIO"`
	PIDs        int     `json:"pids"`
}

type StackStatsResponse struct {
	StackID     string           `json:"stackId"`
	Containers  []ContainerStats `json:"containers"`
	CollectedAt string           `json:"collectedAt"`
}

type statsCacheEntry struct {
	stats     []ContainerStats
	timestamp time.Time
}

var (
	statsCache   = make(map[string]statsCacheEntry)
	statsCacheMu sync.Mutex
)

func GetStackStats(composePath string) (*StackStatsResponse, error) {
	statsCacheMu.Lock()
	if entry, ok := statsCache[composePath]; ok {
		if time.Since(entry.timestamp) < 2*time.Second {
			statsCacheMu.Unlock()
			return &StackStatsResponse{
				Containers:  entry.stats,
				CollectedAt: entry.timestamp.UTC().Format(time.RFC3339),
			}, nil
		}
	}
	statsCacheMu.Unlock()

	// This uses the shared cache in docker.go, avoiding redundant calls
	containersList, err := GetComposeContainers(composePath)
	if err != nil {
		return nil, err
	}

	if len(containersList) == 0 {
		return &StackStatsResponse{
			Containers:  []ContainerStats{},
			CollectedAt: time.Now().UTC().Format(time.RFC3339),
		}, nil
	}

	// Only running containers have resource usage to sample.
	var containerNames []string
	serviceByContainer := make(map[string]string, len(containersList))
	for _, c := range containersList {
		if c.Name != "" && strings.EqualFold(c.State, ContainerStateRunning) {
			containerNames = append(containerNames, c.Name)
			serviceByContainer[c.Name] = c.Service
		}
	}

	if len(containerNames) == 0 {
		return &StackStatsResponse{
			Containers:  []ContainerStats{},
			CollectedAt: time.Now().UTC().Format(time.RFC3339),
		}, nil
	}

	const format = "{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}\t{{.NetIO}}\t{{.BlockIO}}\t{{.PIDs}}"
	args := []string{"stats", "--no-stream", "--format", format}
	args = append(args, containerNames...)

	statsOutput, err := DockerOutputBytes(args...)
	if err != nil {
		return nil, err
	}

	containers, err := parseDockerStats(statsOutput, serviceByContainer)
	if err != nil {
		return nil, err
	}

	statsCacheMu.Lock()
	statsCache[composePath] = statsCacheEntry{
		stats:     containers,
		timestamp: time.Now(),
	}
	statsCacheMu.Unlock()

	return &StackStatsResponse{
		Containers:  containers,
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// parseDockerStats parses `docker stats` output in the tab-separated format
// requested by GetStackStats. serviceByContainer maps container names to their
// Compose service keys, as `docker compose ps` reports them; container names
// cannot be split reliably because project names may contain dashes.
func parseDockerStats(output []byte, serviceByContainer map[string]string) ([]ContainerStats, error) {
	var containers []ContainerStats
	lines := bytes.Split(bytes.TrimSpace(output), []byte("\n"))
	for _, line := range lines {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}

		parts := bytes.Split(line, []byte("\t"))
		if len(parts) < 7 {
			continue
		}

		name := string(parts[0])
		stats := ContainerStats{
			Name:       name,
			Service:    serviceByContainer[name],
			CPUPercent: parsePercent(parts[1]),
			MemPercent: parsePercent(parts[3]),
			NetIO:      string(parts[4]),
			BlockIO:    string(parts[5]),
			PIDs:       parseInt(parts[6]),
		}

		// Parse memory usage (e.g., "100MiB / 8GiB")
		if before, after, found := bytes.Cut(parts[2], []byte(" / ")); found {
			stats.MemoryUsage = parseBytes(before)
			stats.MemoryLimit = parseBytes(after)
		}

		containers = append(containers, stats)
	}
	return containers, nil
}

func StreamStackStats(ctx context.Context, composePath string, interval time.Duration) <-chan *StackStatsResponse {
	ch := make(chan *StackStatsResponse)

	go func() {
		defer close(ch)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		if stats, err := GetStackStats(composePath); err == nil {
			select {
			case ch <- stats:
			case <-ctx.Done():
				return
			}
		}

		for {
			select {
			case <-ticker.C:
				stats, err := GetStackStats(composePath)
				if err != nil {
					continue
				}
				select {
				case ch <- stats:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	return ch
}

func parsePercent(b []byte) float64 {
	b = bytes.TrimSpace(b)
	b = bytes.TrimSuffix(b, []byte("%"))
	// Trim again in case there was a space before the %
	b = bytes.TrimSpace(b)

	val, err := strconv.ParseFloat(string(b), 64)
	if err != nil {
		return 0
	}
	return val
}

func parseInt(b []byte) int {
	b = bytes.TrimSpace(b)
	val, err := strconv.Atoi(string(b))
	if err != nil {
		return 0
	}
	return val
}

func parseBytes(b []byte) int64 {
	b = bytes.TrimSpace(b)
	multiplier := int64(1)

	switch {
	case bytes.HasSuffix(b, []byte("GiB")):
		multiplier = 1024 * 1024 * 1024
		b = bytes.TrimSuffix(b, []byte("GiB"))
	case bytes.HasSuffix(b, []byte("MiB")):
		multiplier = 1024 * 1024
		b = bytes.TrimSuffix(b, []byte("MiB"))
	case bytes.HasSuffix(b, []byte("KiB")):
		multiplier = 1024
		b = bytes.TrimSuffix(b, []byte("KiB"))
	case bytes.HasSuffix(b, []byte("B")):
		b = bytes.TrimSuffix(b, []byte("B"))
	}

	b = bytes.TrimSpace(b)
	val, err := strconv.ParseFloat(string(b), 64)
	if err != nil {
		return 0
	}
	return int64(val * float64(multiplier))
}
