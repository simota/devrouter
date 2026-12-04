package devrouter

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	watchActionRestart    = "restart"
	watchActionRestartAll = "restart-all"
	watchActionIgnore     = "ignore"

	watchEventCreated  = "created"
	watchEventModified = "modified"
	watchEventDeleted  = "deleted"
)

// WatchConfig holds file watching configuration. The same type is read from
// the watch section of devrouter.yaml and from the watch start API.
//
// Debounce is written as a duration string such as "500ms" in YAML and as
// integer nanoseconds in JSON; zero means defaultWatchDebounce.
type WatchConfig struct {
	// Enabled in devrouter.yaml makes `devrouter ui` start watching a stack
	// after each `devrouter up`.
	Enabled  bool          `yaml:"enabled" json:"enabled"`
	Debounce time.Duration `yaml:"debounce" json:"debounce"`
	// Rules are matched in order; the first match decides the action. With no
	// rules, defaultWatchRules apply.
	Rules []WatchRule `yaml:"rules" json:"rules"`
}

const defaultWatchDebounce = 500 * time.Millisecond

func defaultWatchRules() []WatchRule {
	return []WatchRule{
		{Pattern: "*.go", Action: watchActionRestart},
		{Pattern: "*.ts", Action: watchActionRestart},
		{Pattern: "*.tsx", Action: watchActionRestart},
		{Pattern: "*.js", Action: watchActionRestart},
		{Pattern: "*.jsx", Action: watchActionRestart},
		{Pattern: "*.py", Action: watchActionRestart},
	}
}

// Validate rejects settings the watcher would otherwise ignore silently.
func (c WatchConfig) Validate() error {
	if c.Debounce < 0 {
		return fmt.Errorf("debounce must not be negative: %s", c.Debounce)
	}
	for i, rule := range c.Rules {
		if strings.TrimSpace(rule.Pattern) == "" {
			return fmt.Errorf("rules[%d]: pattern is required", i)
		}
		if _, err := filepath.Match(rule.Pattern, ""); err != nil {
			return fmt.Errorf("rules[%d]: invalid pattern %q: %w", i, rule.Pattern, err)
		}
		switch rule.Action {
		case watchActionRestart, watchActionRestartAll, watchActionIgnore:
		default:
			return fmt.Errorf("rules[%d]: action %q must be %s, %s or %s",
				i, rule.Action, watchActionRestart, watchActionRestartAll, watchActionIgnore)
		}
	}
	return nil
}

// withRequest applies the fields a watch start request sets on top of the
// stack's configured settings, fills defaults, and enables watching.
func (c WatchConfig) withRequest(req WatchConfig) WatchConfig {
	if len(req.Rules) > 0 {
		c.Rules = req.Rules
	}
	if req.Debounce != 0 {
		c.Debounce = req.Debounce
	}
	if len(c.Rules) == 0 {
		c.Rules = defaultWatchRules()
	}
	c.Enabled = true
	return c
}

// WatchRule defines a pattern and action for file changes
type WatchRule struct {
	Pattern string `yaml:"pattern" json:"pattern"` // glob pattern like "apps/web/**/*.ts"
	Action  string `yaml:"action" json:"action"`   // restart, restart-all, ignore
}

// WatchEvent represents a file change event
type WatchEvent struct {
	Path          string    `json:"path"`
	Action        string    `json:"action"` // created, modified, deleted
	Timestamp     time.Time `json:"timestamp"`
	MatchedRule   string    `json:"matchedRule,omitempty"`
	TargetService string    `json:"targetService,omitempty"`
}

// WatchStatus is the watch state of a stack as served to the UI. The lists
// are never null; RepoPath is "" when the stack is not being watched.
type WatchStatus struct {
	Enabled      bool         `json:"enabled"`
	Watching     bool         `json:"watching"`
	RepoPath     string       `json:"repoPath"`
	WatchedPaths int          `json:"watchedPaths"`
	RecentEvents []WatchEvent `json:"recentEvents"`
	Rules        []WatchRule  `json:"rules"`
}

// StackWatcher watches files for a specific stack
type StackWatcher struct {
	// stack is the registry record the watcher was started for. A new `up`
	// gives the stack a new revision and the UI server restarts the watcher.
	stack           StackRecord
	config          WatchConfig
	watcher         *fsnotify.Watcher
	mu              sync.RWMutex
	events          []WatchEvent
	maxEvents       int
	debounceMap     map[string]*time.Timer
	debounceMu      sync.Mutex
	stopCh          chan struct{}
	running         bool
	serviceMatchers []serviceMatcher
}

// Global watcher registry. Every access to a stack's entry is keyed by the
// stack ID, never by a name.
var (
	watcherRegistry   = make(map[string]*StackWatcher)
	watcherRegistryMu sync.RWMutex
)

// Watch event subscriptions belong to the stack, not to a watcher instance,
// so open streams keep receiving events when a watcher is replaced (a new
// `up`, or a start request with different rules).
var (
	watchSubscribers   = make(map[string]map[chan WatchEvent]struct{})
	watchSubscribersMu sync.Mutex
)

func publishWatchEvent(stackID string, event WatchEvent) {
	watchSubscribersMu.Lock()
	defer watchSubscribersMu.Unlock()
	for ch := range watchSubscribers[stackID] {
		select {
		case ch <- event:
		default:
			// Subscriber is not keeping up; drop the event for it.
		}
	}
}

// NewStackWatcher creates a new file watcher for a stack
func NewStackWatcher(stack StackRecord, config WatchConfig) (*StackWatcher, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	sw := &StackWatcher{
		stack:           stack,
		config:          config,
		watcher:         watcher,
		events:          make([]WatchEvent, 0),
		maxEvents:       100,
		debounceMap:     make(map[string]*time.Timer),
		stopCh:          make(chan struct{}),
		serviceMatchers: buildServiceMatchers(stack.Services),
	}

	return sw, nil
}

// Start begins watching files
func (sw *StackWatcher) Start() error {
	sw.mu.Lock()
	if sw.running {
		sw.mu.Unlock()
		return nil
	}
	sw.running = true
	sw.mu.Unlock()

	// Add directories to watch
	err := filepath.Walk(sw.stack.RepoPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Skip inaccessible paths
		}
		if info.IsDir() {
			// Skip common non-source directories
			name := info.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" ||
				name == ".next" || name == "dist" || name == "build" ||
				name == "__pycache__" || name == ".cache" {
				return filepath.SkipDir
			}
			if err := sw.watcher.Add(path); err != nil {
				log.Printf("Failed to watch path %s: %v", path, err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	go sw.eventLoop()
	return nil
}

// Stop stops watching files
func (sw *StackWatcher) Stop() {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	if !sw.running {
		return
	}

	close(sw.stopCh)
	sw.watcher.Close()
	sw.running = false

	// Cancel pending debounce timers
	sw.debounceMu.Lock()
	for _, timer := range sw.debounceMap {
		timer.Stop()
	}
	sw.debounceMap = make(map[string]*time.Timer)
	sw.debounceMu.Unlock()
}

// GetStatus returns the current watch status
func (sw *StackWatcher) GetStatus() WatchStatus {
	sw.mu.RLock()
	defer sw.mu.RUnlock()

	return WatchStatus{
		Enabled:      sw.config.Enabled,
		Watching:     sw.running,
		RepoPath:     sw.stack.RepoPath,
		WatchedPaths: len(sw.watcher.WatchList()),
		RecentEvents: append([]WatchEvent{}, sw.events...),
		Rules:        append([]WatchRule{}, sw.config.Rules...),
	}
}

func (sw *StackWatcher) eventLoop() {
	for {
		select {
		case <-sw.stopCh:
			return
		case event, ok := <-sw.watcher.Events:
			if !ok {
				return
			}
			sw.handleEvent(event)
		case err, ok := <-sw.watcher.Errors:
			if !ok {
				return
			}
			log.Printf("Watcher error for stack %s: %v", sw.stack.ID, err)
		}
	}
}

func (sw *StackWatcher) handleEvent(event fsnotify.Event) {
	// Skip non-change events
	if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Remove|fsnotify.Rename) == 0 {
		return
	}

	// Get relative path
	relPath, err := filepath.Rel(sw.stack.RepoPath, event.Name)
	if err != nil {
		relPath = event.Name
	}

	// Find matching rule
	matchedRule := sw.findMatchingRule(relPath)
	if matchedRule != nil && matchedRule.Action == watchActionIgnore {
		return
	}

	// Debounce events
	sw.debounceMu.Lock()
	if timer, exists := sw.debounceMap[event.Name]; exists {
		timer.Stop()
	}

	debounce := sw.config.Debounce
	if debounce == 0 {
		debounce = defaultWatchDebounce
	}

	sw.debounceMap[event.Name] = time.AfterFunc(debounce, func() {
		sw.processEvent(event, relPath, matchedRule)
	})
	sw.debounceMu.Unlock()
}

func (sw *StackWatcher) processEvent(event fsnotify.Event, relPath string, rule *WatchRule) {
	action := watchEventModified
	if event.Op&fsnotify.Create != 0 {
		action = watchEventCreated
	} else if event.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
		action = watchEventDeleted
	}

	matchedRuleName := ""
	if rule != nil {
		matchedRuleName = rule.Pattern
	}

	normalizedPath := NormalizeRelPath(relPath)
	targetService := sw.matchService(normalizedPath)
	targetServiceName := ""
	if targetService != nil {
		targetServiceName = targetService.name
	}

	watchEvent := WatchEvent{
		Path:          normalizedPath,
		Action:        action,
		Timestamp:     time.Now(),
		MatchedRule:   matchedRuleName,
		TargetService: targetServiceName,
	}

	// Add to history
	sw.mu.Lock()
	sw.events = append(sw.events, watchEvent)
	if len(sw.events) > sw.maxEvents {
		sw.events = sw.events[1:]
	}
	sw.mu.Unlock()

	publishWatchEvent(sw.stack.ID, watchEvent)

	// Execute action if rule matched
	if rule != nil && rule.Action != "" && rule.Action != watchActionIgnore {
		sw.executeAction(rule.Action, targetService)
	}
}

func (sw *StackWatcher) findMatchingRule(path string) *WatchRule {
	for i := range sw.config.Rules {
		rule := &sw.config.Rules[i]
		if matchGlob(rule.Pattern, path) {
			return rule
		}
	}
	return nil
}

func (sw *StackWatcher) executeAction(action string, target *serviceMatcher) {
	log.Printf("Executing action '%s' for stack %s", action, sw.stack.ID)

	opts := RestartOptions{Trigger: RestartTriggerFileChange}
	switch action {
	case watchActionRestart:
		if target == nil {
			log.Printf("Watch restart skipped: no matching service for stack %s", sw.stack.ID)
			return
		}
		opts.Service = target.name
	case watchActionRestartAll:
	default:
		return
	}
	go func() {
		if err := Restart(sw.stack, opts); err != nil {
			log.Printf("Watch %s failed for stack %s: %v", action, sw.stack.ID, err)
		}
	}()
}

// matchGlob performs simple glob matching
func matchGlob(pattern, path string) bool {
	// Convert glob pattern to work with filepath.Match
	// Handle ** for recursive matching
	if strings.Contains(pattern, "**") {
		parts := strings.Split(pattern, "**")
		if len(parts) == 2 {
			prefix := strings.TrimSuffix(parts[0], "/")
			suffix := strings.TrimPrefix(parts[1], "/")

			// Check if path starts with prefix
			if prefix != "" && !strings.HasPrefix(path, prefix) {
				return false
			}

			// Check if path ends with suffix pattern
			if suffix != "" {
				pathSuffix := path
				if prefix != "" {
					pathSuffix = strings.TrimPrefix(path, prefix)
					pathSuffix = strings.TrimPrefix(pathSuffix, "/")
				}
				matched, _ := filepath.Match(suffix, filepath.Base(pathSuffix))
				return matched
			}
			return true
		}
	}

	matched, _ := filepath.Match(pattern, path)
	if matched {
		return true
	}

	// Try matching against basename
	matched, _ = filepath.Match(pattern, filepath.Base(path))
	return matched
}

// GetStackWatcher returns an existing watcher for a stack
func GetStackWatcher(stackID string) *StackWatcher {
	watcherRegistryMu.RLock()
	defer watcherRegistryMu.RUnlock()
	return watcherRegistry[stackID]
}

// StartWatching starts (or replaces) the watcher for a registered stack.
func StartWatching(stack StackRecord, config WatchConfig) error {
	watcherRegistryMu.Lock()
	defer watcherRegistryMu.Unlock()
	return startWatchingLocked(stack, config)
}

func startWatchingLocked(stack StackRecord, config WatchConfig) error {
	if !config.Enabled {
		return nil
	}
	stopWatchingLocked(stack.ID)

	watcher, err := NewStackWatcher(stack, config)
	if err != nil {
		return err
	}
	if err := watcher.Start(); err != nil {
		watcher.Stop()
		return err
	}
	watcherRegistry[stack.ID] = watcher
	return nil
}

type serviceMatcher struct {
	name          string
	workspacePath string
}

func buildServiceMatchers(services []ServiceRecord) []serviceMatcher {
	matchers := make([]serviceMatcher, 0, len(services))
	for _, svc := range services {
		workspace := NormalizeRelPath(svc.WorkspacePath)
		if workspace == "" {
			continue
		}
		matchers = append(matchers, serviceMatcher{
			name:          svc.Name,
			workspacePath: workspace,
		})
	}

	sort.Slice(matchers, func(i, j int) bool {
		return len(matchers[i].workspacePath) > len(matchers[j].workspacePath)
	})

	return matchers
}

func (sw *StackWatcher) matchService(relPath string) *serviceMatcher {
	if relPath == "" {
		return nil
	}
	for i := range sw.serviceMatchers {
		matcher := &sw.serviceMatchers[i]
		if pathHasPrefix(relPath, matcher.workspacePath) {
			return matcher
		}
	}
	return nil
}

func pathHasPrefix(path, prefix string) bool {
	if path == prefix {
		return true
	}
	return strings.HasPrefix(path, prefix+"/")
}

// watchReconciler keeps the UI server's watchers in line with the registry.
// It is not safe for concurrent use; the server calls it from its sync loop.
type watchReconciler struct {
	// seen maps a stack ID to the revision already reconciled, so a watcher
	// the user stopped stays stopped until the stack's next `up`.
	seen map[string]string
}

func newWatchReconciler() *watchReconciler {
	return &watchReconciler{seen: make(map[string]string)}
}

// reconcile handles each registered stack once per revision: it starts
// watching when the stack's devrouter.yaml sets watch.enabled (replacing any
// watcher started through the API), and otherwise restarts an existing
// watcher with the new stack record and the same settings. A revision whose
// configuration cannot be read or whose watcher fails to start is retried on
// the next pass. Watchers of stacks no longer in the registry are stopped.
func (wr *watchReconciler) reconcile(reg Registry) {
	registered := make(map[string]bool, len(reg.Stacks))
	for _, stack := range reg.Stacks {
		registered[stack.ID] = true
		if revision, ok := wr.seen[stack.ID]; ok && revision == stack.Revision {
			continue
		}
		if err := reconcileStackWatcher(stack); err != nil {
			log.Printf("Watch not started for stack %s: %v", stack.ID, err)
			continue
		}
		wr.seen[stack.ID] = stack.Revision
	}

	for id := range wr.seen {
		if !registered[id] {
			delete(wr.seen, id)
		}
	}
	watcherRegistryMu.Lock()
	defer watcherRegistryMu.Unlock()
	for id := range watcherRegistry {
		if !registered[id] {
			stopWatchingLocked(id)
		}
	}
}

// reconcileStackWatcher decides and applies one stack's watcher under the
// registry lock, so a concurrent stop or start request is not overwritten
// with a decision based on an older state.
func reconcileStackWatcher(stack StackRecord) error {
	cfg, err := LoadStackConfig(stack)
	if err != nil {
		return err
	}

	watcherRegistryMu.Lock()
	defer watcherRegistryMu.Unlock()
	existing := watcherRegistry[stack.ID]
	var config WatchConfig
	switch {
	case existing != nil && existing.stack.Revision == stack.Revision:
		return nil // already started for this revision through the API
	case cfg.Watch.Enabled:
		config = cfg.Watch.withRequest(WatchConfig{})
	case existing != nil:
		config = existing.config
	default:
		return nil
	}
	return startWatchingLocked(stack, config)
}

// StopWatching stops file watching for a stack
func StopWatching(stackID string) {
	watcherRegistryMu.Lock()
	defer watcherRegistryMu.Unlock()
	stopWatchingLocked(stackID)
}

func stopWatchingLocked(stackID string) {
	if watcher, ok := watcherRegistry[stackID]; ok {
		watcher.Stop()
		delete(watcherRegistry, stackID)
	}
}

// GetWatchStatus returns the watch status for a stack
func GetWatchStatus(stackID string) *WatchStatus {
	watcherRegistryMu.RLock()
	watcher := watcherRegistry[stackID]
	watcherRegistryMu.RUnlock()

	if watcher == nil {
		return nil
	}

	status := watcher.GetStatus()
	return &status
}

// StreamWatchEvents streams a stack's watch events. The channel is closed at
// once when the stack is not being watched; otherwise it stays open, across
// watcher replacements, until cleanup is called.
func StreamWatchEvents(stackID string) (<-chan WatchEvent, func()) {
	if GetStackWatcher(stackID) == nil {
		ch := make(chan WatchEvent)
		close(ch)
		return ch, func() {}
	}

	ch := make(chan WatchEvent, 100)
	watchSubscribersMu.Lock()
	if watchSubscribers[stackID] == nil {
		watchSubscribers[stackID] = make(map[chan WatchEvent]struct{})
	}
	watchSubscribers[stackID][ch] = struct{}{}
	watchSubscribersMu.Unlock()

	cleanup := func() {
		watchSubscribersMu.Lock()
		defer watchSubscribersMu.Unlock()
		delete(watchSubscribers[stackID], ch)
		if len(watchSubscribers[stackID]) == 0 {
			delete(watchSubscribers, stackID)
		}
	}
	return ch, cleanup
}

// WatchEventJSON returns watch event as JSON bytes
func WatchEventJSON(event WatchEvent) []byte {
	data, _ := json.Marshal(event)
	return data
}
