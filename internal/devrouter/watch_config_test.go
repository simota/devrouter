package devrouter

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const watchConfigYAML = `stack: watched
compose: compose.yaml
watch:
  enabled: true
  debounce: 250ms
  rules:
    - pattern: "*.md"
      action: ignore
    - pattern: "*.ts"
      action: restart-all
`

var configuredWatch = WatchConfig{
	Enabled:  true,
	Debounce: 250 * time.Millisecond,
	Rules: []WatchRule{
		{Pattern: "*.md", Action: watchActionIgnore},
		{Pattern: "*.ts", Action: watchActionRestartAll},
	},
}

// upWatchedStack starts a stack through Up so the registry record carries
// the configuration path, as it does for real users.
func upWatchedStack(t *testing.T, h *registryHarness, name, config string) StackRecord {
	t.Helper()
	repo := h.repo(t, name)
	if config != "" {
		writeTestFile(t, filepath.Join(repo, "devrouter.yaml"), config)
	}
	record, _, err := Up(repo, UpOptions{ComposePath: "compose.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { StopWatching(record.ID) })
	return record
}

func startWatchRequest(t *testing.T, stackID, body string) *httptest.ResponseRecorder {
	t.Helper()
	handler := NewServer(ServerConfig{}).setupRoutes()
	req := httptest.NewRequest(http.MethodPost, "/api/stacks/"+stackID+"/watch/start", strings.NewReader(body))
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func TestStartWatchUsesStackConfiguration(t *testing.T) {
	h := newRegistryHarness(t)
	stack := upWatchedStack(t, h, "watched", watchConfigYAML)

	rr := startWatchRequest(t, stack.ID, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rr.Code, rr.Body.String())
	}
	if got := GetStackWatcher(stack.ID).config; !reflect.DeepEqual(got, configuredWatch) {
		t.Errorf("config = %+v, want devrouter.yaml settings %+v", got, configuredWatch)
	}

	// Fields in the request replace the configured ones; the rest are kept.
	rr = startWatchRequest(t, stack.ID, `{"rules":[{"pattern":"*.go","action":"restart"}]}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rr.Code, rr.Body.String())
	}
	want := WatchConfig{
		Enabled:  true,
		Debounce: configuredWatch.Debounce,
		Rules:    []WatchRule{{Pattern: "*.go", Action: watchActionRestart}},
	}
	if got := GetStackWatcher(stack.ID).config; !reflect.DeepEqual(got, want) {
		t.Errorf("config = %+v, want %+v", got, want)
	}
}

func TestStartWatchReportsInvalidStackConfiguration(t *testing.T) {
	h := newRegistryHarness(t)
	stack := upWatchedStack(t, h, "broken", watchConfigYAML)
	writeTestFile(t, filepath.Join(stack.RepoPath, "devrouter.yaml"), "watch:\n  debounce: soon\n")

	rr := startWatchRequest(t, stack.ID, "")
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body: %s", rr.Code, rr.Body.String())
	}
	var response APIError
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Code != "CONFIG_ERROR" || !strings.Contains(response.Message, "devrouter.yaml") {
		t.Errorf("response = %+v, want CONFIG_ERROR naming the file", response)
	}
	if GetStackWatcher(stack.ID) != nil {
		t.Error("watcher started with an unreadable configuration")
	}
}

func TestWatchReconcilerFollowsRegistry(t *testing.T) {
	h := newRegistryHarness(t)
	enabled := upWatchedStack(t, h, "enabled", watchConfigYAML)
	manual := upWatchedStack(t, h, "manual", "stack: manual\n")
	reconciler := newWatchReconciler()
	registry := func() Registry {
		t.Helper()
		reg, err := LoadRegistry()
		if err != nil {
			t.Fatal(err)
		}
		return reg
	}

	reconciler.reconcile(registry())
	started := GetStackWatcher(enabled.ID)
	if started == nil {
		t.Fatal("watch.enabled did not start a watcher")
	}
	if !reflect.DeepEqual(started.config, configuredWatch) {
		t.Errorf("config = %+v, want %+v", started.config, configuredWatch)
	}
	if GetStackWatcher(manual.ID) != nil {
		t.Error("watcher started for a stack without watch.enabled")
	}

	reconciler.reconcile(registry())
	if GetStackWatcher(enabled.ID) != started {
		t.Error("an unchanged stack's watcher was replaced")
	}

	// A user's stop lasts until the stack is started again.
	StopWatching(enabled.ID)
	reconciler.reconcile(registry())
	if GetStackWatcher(enabled.ID) != nil {
		t.Error("a stopped watcher was restarted for the same revision")
	}

	// A watcher started through the API follows a new `up`, keeping its rules.
	manualRules := WatchConfig{Enabled: true, Rules: []WatchRule{{Pattern: "*.go", Action: watchActionRestart}}}
	if err := StartWatching(manual, manualRules); err != nil {
		t.Fatal(err)
	}
	reconciler.reconcile(registry())
	upAgain := func(stack StackRecord) StackRecord {
		t.Helper()
		record, _, err := Up(stack.RepoPath, UpOptions{ComposePath: "compose.yaml"})
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	manual = upAgain(manual)
	enabled = upAgain(enabled)
	reconciler.reconcile(registry())
	if w := GetStackWatcher(manual.ID); w == nil || w.stack.Revision != manual.Revision || !reflect.DeepEqual(w.config, manualRules) {
		t.Errorf("manual watcher after up = %+v, want revision %s with its rules", w, manual.Revision)
	}
	if w := GetStackWatcher(enabled.ID); w == nil || w.stack.Revision != enabled.Revision {
		t.Error("watch.enabled did not restart watching after a new up")
	}

	// Watchers stop with their stack.
	if _, err := Down(DownOptions{Target: enabled.ID}); err != nil {
		t.Fatal(err)
	}
	reconciler.reconcile(registry())
	if GetStackWatcher(enabled.ID) != nil {
		t.Error("watcher kept running after its stack was removed")
	}
	if GetStackWatcher(manual.ID) == nil {
		t.Error("an unrelated watcher was stopped")
	}
}

func TestRestartRecordsHistory(t *testing.T) {
	h := newRegistryHarness(t)
	stack := upWatchedStack(t, h, "restarts", "stack: restarts\n")
	service := stack.Services[0]

	if err := Restart(stack, RestartOptions{Service: service.ComposeService, Trigger: RestartTriggerManual}); err != nil {
		t.Fatal(err)
	}
	if err := Restart(stack, RestartOptions{Build: true, Trigger: RestartTriggerManual}); err != nil {
		t.Fatal(err)
	}
	if err := Restart(stack, RestartOptions{Service: "missing"}); err == nil {
		t.Error("restart of an unknown service succeeded")
	}
	unnamed := stack
	unnamed.Services = []ServiceRecord{{Name: "legacy"}}
	if err := Restart(unnamed, RestartOptions{Service: "legacy"}); err == nil {
		t.Error("restart of a service without a compose name succeeded (it would restart the whole stack)")
	}

	// The file watcher restarts through the same operation, asynchronously.
	watcher, err := NewStackWatcher(stack, WatchConfig{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { watcher.watcher.Close() })
	watcher.executeAction(watchActionRestartAll, nil)

	want := []HistoryEvent{
		{Type: EventTypeRestart, Stack: stack.Name, StackID: stack.ID, Service: service.Name, Trigger: RestartTriggerManual},
		{Type: EventTypeRestart, Stack: stack.Name, StackID: stack.ID, Service: "*", Trigger: RestartTriggerManual},
		{Type: EventTypeRestart, Stack: stack.Name, StackID: stack.ID, Service: "*", Trigger: RestartTriggerFileChange},
	}
	deadline := time.Now().Add(5 * time.Second)
	var got []HistoryEvent
	for {
		events, err := LoadEvents(stack.ID, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		got = got[:0]
		for _, event := range events {
			if event.Type == EventTypeRestart {
				event.Timestamp = ""
				got = append(got, event)
			}
		}
		if len(got) >= len(want) || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// LoadEvents sorts newest first with one-second timestamps; compare as sets.
	for _, w := range want {
		found := false
		for _, g := range got {
			if reflect.DeepEqual(g, w) {
				found = true
			}
		}
		if !found {
			t.Errorf("history lacks %+v; got %+v", w, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("recorded %d restarts, want %d: %+v", len(got), len(want), got)
	}
}

func TestWatchRoutesAcceptStackName(t *testing.T) {
	h := newRegistryHarness(t)
	stack := upWatchedStack(t, h, "named", watchConfigYAML)
	handler := NewServer(ServerConfig{}).setupRoutes()
	call := func(method, path string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(method, path, nil))
		return rr
	}

	if rr := call(http.MethodPost, "/api/stacks/"+stack.Name+"/watch/start"); rr.Code != http.StatusOK {
		t.Fatalf("start by name: %d %s", rr.Code, rr.Body.String())
	}
	var status WatchStatus
	if err := json.Unmarshal(call(http.MethodGet, "/api/stacks/"+stack.Name+"/watch").Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.Watching {
		t.Error("status by name does not report the running watcher")
	}
	if rr := call(http.MethodPost, "/api/stacks/"+stack.Name+"/watch/stop"); rr.Code != http.StatusOK {
		t.Fatalf("stop by name: %d", rr.Code)
	}
	if GetStackWatcher(stack.ID) != nil {
		t.Error("stop by name left the watcher running")
	}
}

func TestWatchStreamSurvivesWatcherReplacement(t *testing.T) {
	h := newRegistryHarness(t)
	stack := upWatchedStack(t, h, "streamed", watchConfigYAML)
	if err := StartWatching(stack, configuredWatch); err != nil {
		t.Fatal(err)
	}
	events, cleanup := StreamWatchEvents(stack.ID)
	defer cleanup()

	// A new `up` replaces the watcher; the open stream must keep working.
	if err := StartWatching(stack, configuredWatch); err != nil {
		t.Fatal(err)
	}
	publishWatchEvent(stack.ID, WatchEvent{Path: "after-replacement.ts"})
	select {
	case event, ok := <-events:
		if !ok || event.Path != "after-replacement.ts" {
			t.Errorf("event = %+v, open = %v", event, ok)
		}
	case <-time.After(time.Second):
		t.Fatal("stream received nothing after the watcher was replaced")
	}

	cleanup()
	watchSubscribersMu.Lock()
	leftover := len(watchSubscribers[stack.ID])
	watchSubscribersMu.Unlock()
	if leftover != 0 {
		t.Errorf("%d subscriptions remain after cleanup", leftover)
	}
}

func TestWatchReconcilerRetriesUnreadableConfiguration(t *testing.T) {
	h := newRegistryHarness(t)
	stack := upWatchedStack(t, h, "retry", watchConfigYAML)
	configPath := filepath.Join(stack.RepoPath, "devrouter.yaml")
	writeTestFile(t, configPath, "watch:\n  debounce: soon\n")
	reg, err := LoadRegistry()
	if err != nil {
		t.Fatal(err)
	}

	reconciler := newWatchReconciler()
	reconciler.reconcile(reg)
	if GetStackWatcher(stack.ID) != nil {
		t.Fatal("watcher started from an unreadable configuration")
	}
	writeTestFile(t, configPath, watchConfigYAML)
	reconciler.reconcile(reg)
	if GetStackWatcher(stack.ID) == nil {
		t.Error("watcher not started once the configuration was fixed")
	}
}
