package devrouter

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A range that crosses midnight must read both days' files, whatever the
// time of day of since and until.
func TestLoadStatsReadsEveryDayOfTheRange(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	write := func(day string, ts string) {
		path, err := StatsPath("stack-1", mustTime(t, day+"T00:00:00Z"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		line := `{"ts":"` + ts + `","service":"web","cpu":1,"mem":1,"memPct":1}` + "\n"
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
	}
	write("2026-01-01", "2026-01-01T23:40:00Z")
	write("2026-01-02", "2026-01-02T00:05:00Z")
	write("2026-01-02", "2026-01-02T01:00:00Z") // after until

	stats, err := LoadStats("stack-1", mustTime(t, "2026-01-01T23:30:00Z"), mustTime(t, "2026-01-02T00:10:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 2 || stats[0].Timestamp != "2026-01-01T23:40:00Z" || stats[1].Timestamp != "2026-01-02T00:05:00Z" {
		t.Fatalf("stats = %+v, want the 23:40 and 00:05 samples", stats)
	}
}

func TestParseStatsRange(t *testing.T) {
	for in, want := range map[string]time.Duration{"1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour} {
		if got, ok := ParseStatsRange(in); !ok || got != want {
			t.Errorf("ParseStatsRange(%q) = %v, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "2h", "1d"} {
		if _, ok := ParseStatsRange(in); ok {
			t.Errorf("ParseStatsRange(%q) accepted", in)
		}
	}
	if _, ok := ParseStatsRange(DefaultStatsRange); !ok {
		t.Error("DefaultStatsRange is not a valid range")
	}
}

func mustTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
