package tailscale

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// OperatorHint is shown when tailscale refuses a command for lack of permission.
const OperatorHint = "sudo tailscale set --operator=$USER"

// Sys runs the tailscale command line.
type Sys struct {
	Timeout time.Duration // for snapshots
}

func NewSys() *Sys { return &Sys{Timeout: 3 * time.Second} }

func (s *Sys) run(timeout time.Duration, args ...string) ([]byte, error) {
	if _, err := exec.LookPath("tailscale"); err != nil {
		return nil, errors.New("tailscale is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tailscale", args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("tailscale timed out")
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		low := strings.ToLower(msg)
		if strings.Contains(low, "denied") || strings.Contains(low, "operator") || strings.Contains(low, "permission") {
			return nil, fmt.Errorf("permission denied. Run: %s", OperatorHint)
		}
		if i := strings.IndexByte(msg, '\n'); i > 0 {
			msg = msg[:i]
		}
		return nil, errors.New(msg)
	}
	return out.Bytes(), nil
}

type jsonNode struct {
	HostName       string
	DNSName        string
	OS             string
	TailscaleIPs   []string
	Online         bool
	ExitNode       bool
	ExitNodeOption bool
	Location       *struct{ Country, City string }
}

type jsonStatus struct {
	BackendState   string
	TailscaleIPs   []string
	Self           jsonNode
	Peer           map[string]jsonNode
	CurrentTailnet *struct{ Name string }
}

func (n jsonNode) name() string {
	if n.HostName != "" {
		return n.HostName
	}
	return strings.SplitN(n.DNSName, ".", 2)[0]
}

func (n jsonNode) ip() string {
	for _, ip := range n.TailscaleIPs {
		if !strings.Contains(ip, ":") {
			return ip
		}
	}
	if len(n.TailscaleIPs) > 0 {
		return n.TailscaleIPs[0]
	}
	return ""
}

func (s *Sys) Snapshot() (State, error) {
	if _, err := exec.LookPath("tailscale"); err != nil {
		return State{Status: StNotInstalled}, nil
	}
	out, err := s.run(s.Timeout, "status", "--json")
	if err != nil {
		return State{Status: StUnknown}, err
	}
	return parse(out)
}

func parse(out []byte) (State, error) {
	var j jsonStatus
	if err := json.Unmarshal(out, &j); err != nil {
		return State{Status: StUnknown}, fmt.Errorf("tailscale status: %w", err)
	}
	st := State{Name: j.Self.name(), SelfIP: j.Self.ip(), SelfOS: j.Self.OS}
	if st.SelfIP == "" && len(j.TailscaleIPs) > 0 {
		st.SelfIP = j.TailscaleIPs[0]
	}
	if j.CurrentTailnet != nil {
		st.Tailnet = j.CurrentTailnet.Name
	}
	switch j.BackendState {
	case "Running":
		st.Status = StConnected
	case "Stopped":
		st.Status = StStopped
	case "NeedsLogin", "NeedsMachineAuth":
		st.Status = StNeedsLogin
	default:
		st.Status = StUnknown
	}
	for _, p := range j.Peer {
		n := Node{Name: p.name(), IP: p.ip(), Online: p.Online, ExitOption: p.ExitNodeOption, ExitActive: p.ExitNode}
		if p.Location != nil {
			n.Country = p.Location.Country
		}
		st.Peers = append(st.Peers, n)
	}
	// Online first, then by name.
	sort.Slice(st.Peers, func(a, b int) bool {
		x, y := st.Peers[a], st.Peers[b]
		if x.Online != y.Online {
			return x.Online
		}
		return strings.ToLower(x.Name) < strings.ToLower(y.Name)
	})
	return st, nil
}

func (s *Sys) SetUp(up bool) error {
	if up {
		_, err := s.run(20*time.Second, "up")
		if err != nil && err.Error() == "tailscale timed out" {
			return errors.New("needs login: run `tailscale up` in a terminal")
		}
		return err
	}
	_, err := s.run(10*time.Second, "down")
	return err
}

func (s *Sys) SetExitNode(node string) error {
	args := []string{"set", "--exit-node="}
	if node != "" {
		args = []string{"set", "--exit-node=" + node, "--exit-node-allow-lan-access"}
	}
	_, err := s.run(10*time.Second, args...)
	return err
}
