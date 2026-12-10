package devrouter

import (
	"context"
	"log"
	"sync"
	"time"
)

const (
	StatsSampleInterval = 1 * time.Minute
)

type StatsCollector struct {
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	mu      sync.Mutex
	running bool
}

var (
	globalCollector   *StatsCollector
	globalCollectorMu sync.Mutex
)

func NewStatsCollector() *StatsCollector {
	ctx, cancel := context.WithCancel(context.Background())
	return &StatsCollector{
		ctx:    ctx,
		cancel: cancel,
	}
}

func (sc *StatsCollector) Start() {
	sc.mu.Lock()
	if sc.running {
		sc.mu.Unlock()
		return
	}
	sc.running = true
	sc.mu.Unlock()

	sc.wg.Add(1)
	go sc.collectLoop()

	log.Printf("Stats collector started (interval: %v)", StatsSampleInterval)
}

func (sc *StatsCollector) Stop() {
	sc.mu.Lock()
	if !sc.running {
		sc.mu.Unlock()
		return
	}
	sc.running = false
	sc.mu.Unlock()

	sc.cancel()
	sc.wg.Wait()

	log.Printf("Stats collector stopped")
}

func (sc *StatsCollector) collectLoop() {
	defer sc.wg.Done()

	select {
	case <-time.After(5 * time.Second):
		sc.collectAllStacks()
	case <-sc.ctx.Done():
		return
	}

	ticker := time.NewTicker(StatsSampleInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			sc.collectAllStacks()
		case <-sc.ctx.Done():
			return
		}
	}
}

func (sc *StatsCollector) collectAllStacks() {
	reg, err := LoadRegistry()
	if err != nil {
		log.Printf("Stats collector: failed to load registry: %v", err)
		return
	}

	if len(reg.Stacks) == 0 {
		return
	}

	for _, stack := range reg.Stacks {
		if err := sc.collectStackStats(stack); err != nil {
			log.Printf("Stats collector: failed to collect stats for %s: %v", stack.ID, err)
		}
	}

	// Prune old history periodically (every hour worth of samples)
	if time.Now().Minute() == 0 {
		if err := PruneOldHistory(); err != nil {
			log.Printf("Stats collector: failed to prune old history: %v", err)
		}
	}
}

func (sc *StatsCollector) collectStackStats(stack StackRecord) error {
	if stack.ComposeFilePath == "" {
		return nil
	}

	stats, err := GetStackStats(stack.ComposeFilePath)
	if err != nil {
		return err
	}

	if len(stats.Containers) == 0 {
		return nil
	}

	now := time.Now().UTC().Format(time.RFC3339)
	entries := make([]StatsEntry, 0, len(stats.Containers))
	for _, c := range stats.Containers {
		entries = append(entries, StatsEntry{
			Timestamp: now,
			Service:   c.Service,
			CPU:       c.CPUPercent,
			Mem:       c.MemoryUsage,
			MemPct:    c.MemPercent,
			NetIO:     c.NetIO,
			BlockIO:   c.BlockIO,
		})
	}

	return AppendStats(stack.ID, entries)
}

func StartGlobalStatsCollector() {
	globalCollectorMu.Lock()
	defer globalCollectorMu.Unlock()

	if globalCollector != nil {
		return
	}

	globalCollector = NewStatsCollector()
	globalCollector.Start()
}

func StopGlobalStatsCollector() {
	globalCollectorMu.Lock()
	defer globalCollectorMu.Unlock()

	if globalCollector == nil {
		return
	}

	globalCollector.Stop()
	globalCollector = nil
}
