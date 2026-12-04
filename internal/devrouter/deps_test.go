package devrouter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The UI rejects null lists and empty envVar/url strings, so the JSON must
// carry [] for no edges and omit envVar/url on depends_on and link edges.
func TestAnalyzeDependenciesJSONContract(t *testing.T) {
	dir := t.TempDir()
	write := func(content string) string {
		path := filepath.Join(dir, "compose.yml")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}

	deps, err := AnalyzeDependencies(write("services:\n  web: {image: node}\n"))
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(deps)
	if !strings.Contains(string(payload), `"edges":[]`) {
		t.Fatalf("edges not encoded as []: %s", payload)
	}

	deps, err = AnalyzeDependencies(write(`services:
  web:
    image: node
    depends_on: [api]
    environment:
      API_URL: http://api:3000
      PORT: 3000
  api: {image: node}
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(deps.Edges) != 2 {
		t.Fatalf("edges = %+v, want depends_on and url", deps.Edges)
	}
	payload, _ = json.Marshal(deps.Edges[0])
	if want := `{"from":"web","to":"api","type":"depends_on"}`; string(payload) != want {
		t.Fatalf("depends_on edge = %s, want %s", payload, want)
	}
	if e := deps.Edges[1]; e.Type != "url" || e.EnvVar != "API_URL" || e.URL != "http://api:3000" {
		t.Fatalf("url edge = %+v", e)
	}
	if got := strings.Join(deps.ServiceNames, ","); got != "api,web" {
		t.Fatalf("serviceNames = %s, want sorted", got)
	}
}

func TestParseComposeEnvironment(t *testing.T) {
	cases := map[string]struct {
		raw  any
		want map[string]string
	}{
		"mapping": {map[string]any{"PORT": 3000, "DEBUG": true, "PASS": nil, "NAME": "x"},
			map[string]string{"PORT": "3000", "DEBUG": "true", "PASS": "", "NAME": "x"}},
		"list": {[]any{"A=1", "B", " C=x=y ", "=ignored", ""},
			map[string]string{"A": "1", "B": "", "C": "x=y"}},
		"missing": {nil, map[string]string{}},
	}
	for name, tc := range cases {
		got := parseComposeEnvironment(tc.raw)
		if len(got) != len(tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
			continue
		}
		for k, v := range tc.want {
			if got[k] != v {
				t.Errorf("%s: %s = %q, want %q", name, k, got[k], v)
			}
		}
	}
}

func TestExtractEnvFromComposeWithoutEnvironmentIsEmptyList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compose.yml")
	if err := os.WriteFile(path, []byte("services:\n  web: {image: node}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	items, err := extractEnvFromCompose(path)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(EnvResponse{StackID: "s", Env: items})
	if !strings.Contains(string(payload), `"env":[]`) {
		t.Fatalf("env not encoded as []: %s", payload)
	}
}
