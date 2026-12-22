package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Sys runs the real cswap command.
type Sys struct {
	Timeout time.Duration
}

func NewSys() *Sys { return &Sys{Timeout: 25 * time.Second} }

func findCswap() (string, error) {
	if p, err := exec.LookPath("cswap"); err == nil {
		return p, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".local", "bin", "cswap")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", ErrNoCswap
}

// run executes cswap and returns stdout. On failure the error carries the
// first useful line of the output.
func (s *Sys) run(args ...string) ([]byte, error) {
	path, err := findCswap()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("cswap timed out after %s", s.Timeout)
		}
		if m := message(out.Bytes()); m != "" {
			return nil, errors.New(m)
		}
		if m := firstLine(errb.String()); m != "" {
			return nil, errors.New(m)
		}
		return nil, fmt.Errorf("cswap failed: %v", err)
	}
	return out.Bytes(), nil
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// message pulls an error or message text out of a JSON reply, "" if none.
func message(b []byte) string {
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return ""
	}
	for _, k := range []string{"error", "message"} {
		switch v := m[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case map[string]any:
			if s, ok := v["message"].(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

type jsonLimit struct {
	Pct       *float64 `json:"pct"`
	Countdown string   `json:"countdown"`
	ResetsAt  string   `json:"resetsAt"`
	Name      string   `json:"name"`
}

type jsonList struct {
	Accounts []struct {
		Number      int    `json:"number"`
		Email       string `json:"email"`
		Alias       string `json:"alias"`
		Active      bool   `json:"active"`
		UsageStatus string `json:"usageStatus"`
		Usage       struct {
			FiveHour *jsonLimit  `json:"fiveHour"`
			SevenDay *jsonLimit  `json:"sevenDay"`
			Scoped   []jsonLimit `json:"scoped"`
		} `json:"usage"`
	} `json:"accounts"`
}

func conv(j *jsonLimit) Limit {
	if j == nil || j.Pct == nil {
		return Limit{Pct: -1}
	}
	t, _ := time.Parse(time.RFC3339, j.ResetsAt) // zero when missing or odd
	return Limit{Name: j.Name, Pct: *j.Pct, Countdown: j.Countdown, ResetsAt: t}
}

// Parse reads the output of `cswap list --json`.
func Parse(b []byte) (State, error) {
	var l jsonList
	if err := json.Unmarshal(b, &l); err != nil {
		return State{}, fmt.Errorf("cswap list: bad JSON: %v", err)
	}
	var st State
	for _, a := range l.Accounts {
		acc := Account{
			Number: a.Number, Email: a.Email, Alias: a.Alias, Active: a.Active,
			Status:   a.UsageStatus,
			FiveHour: conv(a.Usage.FiveHour), SevenDay: conv(a.Usage.SevenDay),
		}
		for i := range a.Usage.Scoped {
			if lim := conv(&a.Usage.Scoped[i]); lim.Pct >= 0 {
				acc.Scoped = append(acc.Scoped, lim)
			}
		}
		st.Accounts = append(st.Accounts, acc)
	}
	return st, nil
}

func (s *Sys) Snapshot() (State, error) {
	b, err := s.run("list", "--json")
	if err != nil {
		return State{}, err
	}
	return Parse(b)
}

func switchResult(b []byte, def string) string {
	if m := message(b); m != "" {
		return m
	}
	return def
}

func (s *Sys) Switch(n int) (string, error) {
	b, err := s.run("switch", fmt.Sprint(n), "--json")
	if err != nil {
		return "", err
	}
	return switchResult(b, fmt.Sprintf("Switched to account %d", n)), nil
}

func (s *Sys) Best() (string, error) {
	b, err := s.run("switch", "--strategy", "best", "--json")
	if err != nil {
		return "", err
	}
	return switchResult(b, "Switched to the best account"), nil
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// lastLine is the last non-empty line of cswap's text output, colors removed.
func lastLine(b []byte) string {
	lines := strings.Split(ansiRe.ReplaceAllString(string(b), ""), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

// Add runs `cswap add`. cswap gets no stdin (exec uses /dev/null), so a
// prompt reads end-of-input and cancels instead of hanging.
func (s *Sys) Add() (string, error) {
	b, err := s.run("add")
	if err != nil {
		return "", err
	}
	if m := lastLine(b); m != "" {
		return m, nil
	}
	return "Added the current account", nil
}
