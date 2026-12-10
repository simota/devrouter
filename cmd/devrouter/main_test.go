package main

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"devrouter/internal/devrouter"
)

func TestParseExecArgs(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		wantTarget  string
		wantCommand []string
		wantOpts    devrouter.ExecOptions
		wantErr     string
	}{
		{
			name:        "with separator and flags",
			args:        []string{"--user", "root", "--workdir", "/app", "stack/service", "--", "npm", "start"},
			wantTarget:  "stack/service",
			wantCommand: []string{"npm", "start"},
			wantOpts: devrouter.ExecOptions{
				User:    "root",
				Workdir: "/app",
			},
		},
		{
			name:        "without separator uses remaining as command",
			args:        []string{"-u", "alice", "-w", "/srv", "stack/service", "bash", "-lc", "echo"},
			wantTarget:  "stack/service",
			wantCommand: []string{"bash", "-lc", "echo"},
			wantOpts: devrouter.ExecOptions{
				User:    "alice",
				Workdir: "/srv",
			},
		},
		{
			name:        "equals style flags",
			args:        []string{"stack/service", "--user=alice", "--workdir=/home/alice", "--", "sh", "-c", "pwd"},
			wantTarget:  "stack/service",
			wantCommand: []string{"sh", "-c", "pwd"},
			wantOpts:    devrouter.ExecOptions{User: "alice", Workdir: "/home/alice"},
		},
		{
			name:    "missing args returns target error",
			args:    []string{},
			wantErr: "target is required",
		},
		{
			name:    "missing command after separator",
			args:    []string{"stack/service", "--"},
			wantErr: "command is required after --",
		},
		{
			name:    "missing command without separator",
			args:    []string{"stack/service"},
			wantErr: "command is required",
		},
		{
			name:    "option without value",
			args:    []string{"-u"},
			wantErr: "missing value for -u",
		},
		{
			name:    "second target before separator",
			args:    []string{"stack/service", "other", "--", "sh"},
			wantErr: "unexpected argument: other",
		},
		{
			name:    "unknown flag surfaces error",
			args:    []string{"--unknown", "stack/service"},
			wantErr: "unknown flag: --unknown",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target, command, opts, err := parseExecArgs(tt.args)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if target != tt.wantTarget {
				t.Fatalf("target mismatch: got %q want %q", target, tt.wantTarget)
			}
			if !reflect.DeepEqual(command, tt.wantCommand) {
				t.Fatalf("command mismatch: got %v want %v", command, tt.wantCommand)
			}
			if opts != tt.wantOpts {
				t.Fatalf("opts mismatch: got %+v want %+v", opts, tt.wantOpts)
			}
		})
	}
}

func TestUIURL(t *testing.T) {
	tests := map[string]string{
		":19847":          "http://localhost:19847",
		"0.0.0.0:19847":   "http://localhost:19847",
		"127.0.0.1:19911": "http://127.0.0.1:19911",
		"[::1]:19847":     "http://[::1]:19847",
		"devbox:8080":     "http://devbox:8080",
	}
	for addr, want := range tests {
		if got := uiURL(addr); got != want {
			t.Errorf("uiURL(%q) = %q, want %q", addr, got, want)
		}
	}
}

func TestParseArgsAcceptsFlagsAfterPositional(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		wantPositional []string
		wantStats      bool
		wantRange      string
		wantErr        bool
	}{
		{name: "flags after positional", args: []string{"mystack", "--stats", "--range", "6h"}, wantPositional: []string{"mystack"}, wantStats: true, wantRange: "6h"},
		{name: "flags before positional", args: []string{"--stats", "mystack"}, wantPositional: []string{"mystack"}, wantStats: true, wantRange: "1h"},
		{name: "terminator keeps flag-like positional", args: []string{"--", "--stats"}, wantPositional: []string{"--stats"}, wantRange: "1h"},
		{name: "no arguments", args: nil, wantRange: "1h"},
		{name: "too many positional", args: []string{"a", "b"}, wantErr: true},
		{name: "unknown flag after positional", args: []string{"a", "--nope"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := flag.NewFlagSet("history", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			stats := fs.Bool("stats", false, "")
			rangeStr := fs.String("range", "1h", "")
			positional, err := parseArgs(fs, tt.args, 1)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got positional %v", positional)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(positional, tt.wantPositional) || *stats != tt.wantStats || *rangeStr != tt.wantRange {
				t.Fatalf("positional=%v stats=%v range=%s", positional, *stats, *rangeStr)
			}
		})
	}
}

func captureUsage(t *testing.T) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	usage()
	os.Stdout = stdout
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// The README command table documents the same commands as `devrouter help`.
func TestREADMECommandTableMatchesUsage(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	commandName := func(line string) string {
		fields := strings.Fields(line)
		if len(fields) > 2 && fields[1] == "daemon" {
			return "daemon " + strings.Split(fields[2], "|")[0]
		}
		return fields[1]
	}
	documented := map[string]bool{}
	rowRe := regexp.MustCompile("^\\| `(devrouter [^`]+)`")
	for _, line := range strings.Split(string(readme), "\n") {
		if m := rowRe.FindStringSubmatch(line); m != nil {
			documented[commandName(m[1])] = true
		}
	}
	used := map[string]bool{}
	for _, line := range strings.Split(captureUsage(t), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "devrouter ") || strings.HasPrefix(line, "devrouter -") {
			continue
		}
		name := commandName(line)
		used[name] = true
		if name == "daemon up" {
			used["daemon down"] = true // usage writes "daemon up|down"
		}
	}
	for name := range used {
		if !documented[name] {
			t.Errorf("command %q is in the usage but not in the README command table", name)
		}
	}
	for name := range documented {
		if !used[name] {
			t.Errorf("README documents %q, which the usage does not list", name)
		}
	}
	if len(used) < 10 {
		t.Fatalf("parsed only %d commands from the usage: %v", len(used), used)
	}
}
