// Package agents is the `jos agents` TUI: Claude account usage and account
// switching through claude-swap (`cswap`).
package agents

import (
	"errors"
	"time"
)

// ErrNoCswap means the cswap command is not installed.
var ErrNoCswap = errors.New("cswap not found")

// Limit is one usage window. Pct is -1 when unknown.
type Limit struct {
	Name      string    // empty for the 5h and 7d windows, the model for scoped limits
	Pct       float64   // 0-100
	Countdown string    // "2h 5m", empty when unknown
	ResetsAt  time.Time // zero when unknown
}

// Account is one claude-swap account.
type Account struct {
	Number   int
	Email    string
	Alias    string
	Active   bool
	Status   string // usageStatus; "ok" or empty when fine
	FiveHour Limit
	SevenDay Limit
	Scoped   []Limit // per-model weekly limits
}

// Name is the alias if there is one, else the email.
func (a Account) Name() string {
	if a.Alias != "" {
		return a.Alias
	}
	if a.Email != "" {
		return a.Email
	}
	return "account"
}

// hasFiveHour is false for a plan without a 5h limit: it reports only the 7d window.
func (a Account) hasFiveHour() bool {
	return a.FiveHour.Pct >= 0 || a.SevenDay.Pct < 0
}

// State is a snapshot of all accounts.
type State struct {
	Accounts []Account
}

// Backend is everything the UI needs from claude-swap.
type Backend interface {
	Snapshot() (State, error)
	// Switch activates account n and returns a short result message.
	Switch(n int) (string, error)
	// Best activates the account the "best" strategy picks.
	Best() (string, error)
	// Add adds the account Claude Code is signed in as.
	Add() (string, error)
}
