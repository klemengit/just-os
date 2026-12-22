package agents

import (
	"fmt"
	"sync"
	"time"
)

// Demo is a fake backend: it runs nothing and changes nothing.
type Demo struct {
	mu     sync.Mutex
	active int
}

func NewDemo() *Demo { return &Demo{active: 1} }

func (d *Demo) Snapshot() (State, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	time.Sleep(400 * time.Millisecond) // show the loading state briefly
	now := time.Now()
	accs := []Account{
		{Number: 1, Email: "work@example.com", Alias: "work",
			FiveHour: Limit{Pct: 34, Countdown: "2h 5m"}, SevenDay: Limit{Pct: 62, Countdown: "3d 4h", ResetsAt: now.Add(76 * time.Hour)},
			Scoped: []Limit{{Name: "Fable", Pct: 12, Countdown: "3d 4h", ResetsAt: now.Add(76 * time.Hour)}}},
		{Number: 2, Email: "personal@example.org", Alias: "personal",
			FiveHour: Limit{Pct: 78, Countdown: "48m"}, SevenDay: Limit{Pct: 91, Countdown: "1d 2h", ResetsAt: now.Add(26 * time.Hour)},
			Scoped: []Limit{{Name: "Fable", Pct: 40, Countdown: "1d 2h", ResetsAt: now.Add(26 * time.Hour)}, {Name: "Sonnet", Pct: 95, Countdown: "1d 2h", ResetsAt: now.Add(26 * time.Hour)}}},
		{Number: 3, Email: "lab@example.net", Alias: "lab",
			FiveHour: Limit{Pct: 0}, SevenDay: Limit{Pct: 10, Countdown: "4d 0h", ResetsAt: now.Add(96 * time.Hour)}},
	}
	for i := range accs {
		accs[i].Active = accs[i].Number == d.active
	}
	return State{Accounts: accs}, nil
}

func (d *Demo) Switch(n int) (string, error) {
	if n < 1 || n > 3 {
		return "", fmt.Errorf("no account %d", n)
	}
	d.mu.Lock()
	d.active = n
	d.mu.Unlock()
	return fmt.Sprintf("Switched to account %d", n), nil
}

func (d *Demo) Best() (string, error) {
	d.mu.Lock()
	d.active = 3
	d.mu.Unlock()
	return "Switched to account 3 (best)", nil
}

func (d *Demo) Add() (string, error) {
	return "Added the current account (demo)", nil
}

// DemoOR is a fake OpenRouter: it needs no key, calls nothing and writes nothing.
type DemoOR struct {
	mu  sync.Mutex
	has bool
}

func NewDemoOR() *DemoOR { return &DemoOR{has: true} }

func (d *DemoOR) Source() Source {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.has {
		return SrcFile
	}
	return SrcNone
}

func (d *DemoOR) Fetch() (Credit, error) {
	if d.Source() == SrcNone {
		return Credit{}, ErrNoKey
	}
	time.Sleep(600 * time.Millisecond)
	return Credit{
		Bought: 50, Used: 12.58, Left: 37.42,
		HasToday: true, Today: 1.27,
		HasDays: true, Week: 8.91, Month: 31.04, TopHasModels: true,
		Top: []ModelCost{{"anthropic/claude-sonnet-4.5", 4.20}, {"google/gemini-2.5-pro", 2.31}, {"deepseek/deepseek-chat", 1.05}},
	}, nil
}

func (d *DemoOR) Balance() (float64, error) { return 37.42, nil }

func (d *DemoOR) Save(string) error {
	d.mu.Lock()
	d.has = true
	d.mu.Unlock()
	return nil
}

func (d *DemoOR) Remove() error {
	d.mu.Lock()
	d.has = false
	d.mu.Unlock()
	return nil
}
