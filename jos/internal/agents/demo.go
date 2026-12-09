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
	accs := []Account{
		{Number: 1, Email: "work@example.com", Alias: "work",
			FiveHour: Limit{Pct: 34, Countdown: "2h 5m"}, SevenDay: Limit{Pct: 62, Countdown: "3d 4h"},
			Scoped: []Limit{{Name: "Fable", Pct: 12, Countdown: "3d 4h"}}},
		{Number: 2, Email: "personal@example.org", Alias: "personal",
			FiveHour: Limit{Pct: 78, Countdown: "48m"}, SevenDay: Limit{Pct: 91, Countdown: "1d 2h"},
			Scoped: []Limit{{Name: "Fable", Pct: 40, Countdown: "1d 2h"}, {Name: "Sonnet", Pct: 95, Countdown: "1d 2h"}}},
		{Number: 3, Email: "lab@example.net", Alias: "lab",
			FiveHour: Limit{Pct: 0}, SevenDay: Limit{Pct: 10, Countdown: "4d 0h"}},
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
