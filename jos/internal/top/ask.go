package top

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const askTask = `Find the cause of high memory or CPU use on this laptop (use the diagnose-high-cpu skill for CPU).
Explain it in plain words and suggest what to close or change.
Do not close, kill or change anything without asking me first.`

// prompt is the task for the agent with the numbers on screen. Window titles
// are left out: web pages set them, so they must not reach an agent as text.
func prompt(st State) string {
	var b strings.Builder
	b.WriteString(askTask + "\n\nSnapshot from `jos top`:\n")
	c := st.CPU
	pct := "unknown"
	if c.Pct >= 0 {
		pct = fmt.Sprintf("%.0f%%", c.Pct)
	}
	fmt.Fprintf(&b, "CPU %s, load %.2f %.2f %.2f\n", pct, c.Load1, c.Load5, c.Load15)
	for _, t := range st.Temps {
		fmt.Fprintf(&b, "Temperature %s %.0f°C\n", t.Name, t.C)
	}
	if g := st.Intel; g != nil {
		fmt.Fprintf(&b, "Intel GPU %d of %d MHz\n", g.Act, g.Max)
	}
	if g := st.Nvidia; g != nil {
		fmt.Fprintf(&b, "NVIDIA GPU %s\n", nvidiaText(*g))
	}
	m := st.Mem
	fmt.Fprintf(&b, "RAM %s total\n", size(m.Total))
	for _, r := range memRows(m) {
		fmt.Fprintf(&b, "  %s: %s\n", r.label, size(r.bytes))
	}
	fmt.Fprintf(&b, "  swap used: %s of %s\n  /tmp holds: %s\n", size(m.SwapUsed), size(m.SwapTotal), size(m.Tmp))
	b.WriteString("Top programs by memory (memory includes swap; CPU is % of the whole processor):\n")
	for _, p := range st.Programs[:min(len(st.Programs), rowsMax)] {
		kind := map[string]string{"terminal": "hc terminal " + p.ID, "service": "user service " + p.ID, "app": "PID " + p.ID}[p.Kind]
		fmt.Fprintf(&b, "  %s (%s): %s, CPU %.0f%%\n", p.Name, kind, size(p.Bytes), p.CPU)
	}
	return b.String()
}

// askAgent starts Claude Code in a new hc terminal with the prompt as its task
// and returns the terminal's address.
func askAgent(task string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if _, err := exec.LookPath("hc"); err != nil {
		return "", errors.New("hc is not installed, so no agent can be started")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	// --no-parent: the agent stays when this window closes.
	cmd := exec.CommandContext(ctx, "hc", "run", "--bg", "--json", "--no-parent", "--cwd", home, "claude", task)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", errors.New(strings.TrimSpace(strings.SplitN(string(ee.Stderr), "\n", 2)[0]))
		}
		return "", fmt.Errorf("hc run failed: %v", err)
	}
	var r struct {
		Address string `json:"address"`
	}
	if json.Unmarshal(out, &r) != nil || r.Address == "" {
		return "", errors.New("hc run gave no terminal address")
	}
	return r.Address, nil
}
