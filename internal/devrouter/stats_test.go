package devrouter

import (
	"reflect"
	"testing"
)

func TestParseDockerStats(t *testing.T) {
	// Sample custom output from docker stats --format "{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}\t{{.NetIO}}\t{{.BlockIO}}\t{{.PIDs}}"
	input := []byte(`myrepo-1a2b3c4d-myrepo-web-1	0.50%	100MiB / 1GiB	9.7%	1kB / 2kB	0B / 0B	12
project-db-1	0.10%	50MiB / 512MiB	9.7%	500B / 500B	10B / 0B	8`)
	services := map[string]string{"myrepo-1a2b3c4d-myrepo-web-1": "myrepo-web", "project-db-1": "db"}

	stats, err := parseDockerStats(input, services)
	if err != nil {
		t.Fatalf("Failed to parse stats: %v", err)
	}

	if len(stats) != 2 {
		t.Errorf("Expected 2 containers, got %d", len(stats))
	}

	if stats[0].Name != "myrepo-1a2b3c4d-myrepo-web-1" || stats[0].Service != "myrepo-web" {
		t.Errorf("Expected myrepo-web container, got %s (%s)", stats[0].Name, stats[0].Service)
	}
	if stats[1].Service != "db" {
		t.Errorf("Expected service db, got %s", stats[1].Service)
	}
	if stats[0].CPUPercent != 0.50 {
		t.Errorf("Expected CPU 0.50, got %f", stats[0].CPUPercent)
	}
	if stats[0].MemoryUsage != 100*1024*1024 { // 100MiB
		t.Errorf("Expected Mem 104857600, got %d", stats[0].MemoryUsage)
	}
	if stats[0].PIDs != 12 {
		t.Errorf("Expected PIDs 12, got %d", stats[0].PIDs)
	}
}

func BenchmarkParseDockerStats(b *testing.B) {
	input := []byte(`project-service-1	0.50%	100MiB / 1GiB	9.7%	1kB / 2kB	0B / 0B	12
project-db-1	0.10%	50MiB / 512MiB	9.7%	500B / 500B	10B / 0B	8`)

	for i := 0; i < b.N; i++ {
		_, _ = parseDockerStats(input, nil)
	}
}

func TestComposeContainerStates(t *testing.T) {
	got := composeContainerStates([]ContainerInfo{
		{Service: "api", State: "Exited"},
		{Service: "web", State: "running"},
		{Service: "web", State: "exited"},
		{Service: "worker", State: "exited"},
		{Service: "worker", State: "running"},
		{Service: "db", State: ""},
	})
	want := map[string]string{"api": "exited", "web": "running", "worker": "running", "db": "unknown"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("states = %v, want %v", got, want)
	}
	if anyContainerRunning(map[string]string{"api": "exited"}) {
		t.Fatal("an exited stack reported a running container")
	}
}
