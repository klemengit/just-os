package vpn

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The runner is `jos vpn _run PORTAL -- gpconnect connect PORTAL ...`. It
// lives in its own session, starts gpconnect through sudo, reads gpconnect's
// status lines, keeps the state file, and watches the ESP tunnel. It ends
// when gpconnect ends. This follows the Omarchy plugin's gpvpn.py.

// gpconnect's own status lines and what they mean; the first hit wins.
var events = []struct{ marker, phase string }{
	{"starting openconnect against", PhaseConnecting},
	{"connected to the gateway; waiting", PhaseWaiting},
	{"tunnel ready over ESP", PhaseReady},
	{"tunnel ready over HTTPS", PhaseReady},
	{"link lost", PhaseReconnecting},
}

// openconnect's line for the tunnel address ("Configured as 10.1.2.3, with
// SSL connected and ESP disabled" for GlobalProtect, "Connected as ..." else).
var addressRe = regexp.MustCompile(`(?:Connected|Configured) as ([0-9a-fA-F.:]+)`)

// The ESP watcher: every sample seconds it reads the tunnel's packet counters.
// ESP is quiet when at least minTX packets went out and nothing came back for
// quiet seconds. It then sends a DNS query to the VPN's DNS server and waits
// probeWait for any packet back, so a tunnel that only sends is not taken for
// dead. Without a DNS server it waits quietUnprobed instead.
const (
	sample        = 2 * time.Second
	quiet         = 20 * time.Second
	quietUnprobed = 60 * time.Second
	minTX         = 3
	probeWait     = 5 * time.Second
	askpassWait   = 300 * time.Second
)

type runner struct {
	d      dirs
	portal string
	argv   []string

	mu           sync.Mutex
	st           stateFile
	cmd          *exec.Cmd
	logf         *os.File
	stopping     bool
	renewed      bool // ESP renewed once with SIGUSR2
	fallback     bool // on HTTPS because ESP went quiet
	restartHTTPS bool // the current gpconnect ends for the HTTPS restart
	done         chan struct{}
}

func (r *runner) update(f func(s *stateFile)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f(&r.st)
	_ = writeStateFile(r.d, r.st)
}

func (r *runner) note(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.logf != nil {
		fmt.Fprintln(r.logf, text)
	}
}

func (r *runner) phase() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st.State
}

// signalTunnel sends sig to sudo (which relays it to openconnect), or to
// openconnect itself when there is no sudo. False if nothing was reachable.
func (r *runner) signalTunnel(sig syscall.Signal) bool {
	if r.cmd == nil || r.cmd.Process == nil {
		return false
	}
	var sudos, ocs []int
	for _, p := range descendants(r.cmd.Process.Pid) {
		switch p.comm {
		case "sudo":
			sudos = append(sudos, p.pid)
		case "openconnect":
			ocs = append(ocs, p.pid)
		}
	}
	targets := sudos
	if len(targets) == 0 {
		targets = ocs
	}
	sent := false
	for _, pid := range targets {
		if syscall.Kill(pid, sig) == nil {
			sent = true
		} else if sig == syscall.SIGTERM { // openconnect started through pkexec runs as root
			_ = exec.Command("pkexec", "kill", "-TERM", fmt.Sprint(pid)).Run()
			sent = true
		}
	}
	return sent
}

// stop brings the tunnel down: openconnect logs off on SIGTERM.
func (r *runner) stop() {
	r.mu.Lock()
	if r.stopping || r.cmd == nil {
		r.mu.Unlock()
		return
	}
	r.stopping = true
	r.mu.Unlock()
	r.update(func(s *stateFile) { s.State, s.Since = PhaseDisconnecting, nowF() })
	// a pending password request would otherwise wait out its timeout
	var req struct {
		PID int `json:"pid"`
	}
	if b, err := os.ReadFile(r.d.request()); err == nil && json.Unmarshal(b, &req) == nil && req.PID > 0 {
		_ = syscall.Kill(req.PID, syscall.SIGTERM)
	}
	if !r.signalTunnel(syscall.SIGTERM) && r.cmd.Process != nil {
		_ = r.cmd.Process.Signal(syscall.SIGTERM) // still logging in: end gpconnect
	}
}

func withNoDTLS(argv []string) []string {
	for _, a := range argv {
		if a == "--no-dtls" {
			return argv
		}
	}
	for _, a := range argv {
		if a == "--" {
			return append(append([]string{}, argv...), "--no-dtls")
		}
	}
	return append(append([]string{}, argv...), "--", "--no-dtls")
}

// writeAskpass writes the SUDO_ASKPASS helper: a script that calls us back.
func (d dirs) writeAskpass() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(d.run, 0o700); err != nil {
		return "", err
	}
	script := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", `'\''`) + "' vpn _askpass \"$@\"\n"
	return d.askpassCmd(), os.WriteFile(d.askpassCmd(), []byte(script), 0o700)
}

func (r *runner) run() int {
	if err := os.MkdirAll(r.d.log, 0o755); err != nil {
		return 1
	}
	askpass, err := r.d.writeAskpass()
	if err != nil {
		return 1
	}
	r.done = make(chan struct{})
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		for range sigs {
			r.stop()
		}
	}()
	r.update(func(s *stateFile) {
		s.State, s.Portal, s.PID, s.Since, s.Started = PhaseLogin, r.portal, os.Getpid(), nowF(), nowF()
	})
	go r.watch()

	logf, err := os.OpenFile(r.d.logFile(), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 1
	}
	defer logf.Close()
	r.logf = logf

	env := append(os.Environ(), "PYTHONUNBUFFERED=1", "SUDO_ASKPASS="+askpass)
	argv := append([]string{r.argv[0], "--elevate", "sudo"}, r.argv[1:]...)
	errMsg, code := "", 0
	for {
		_ = os.Remove(r.d.count())
		r.note("$ " + strings.Join(argv, " "))
		pr, pw, _ := os.Pipe()
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Env, cmd.Stdout, cmd.Stderr = env, pw, pw
		r.mu.Lock()
		r.cmd = cmd
		r.mu.Unlock()
		if err := cmd.Start(); err != nil {
			pw.Close()
			pr.Close()
			close(r.done)
			_ = writeStateFile(r.d, stateFile{State: PhaseFailed, Since: nowF(), Detail: "cannot run " + argv[0] + ": " + err.Error()})
			return 127
		}
		pw.Close()
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			line := sc.Text()
			r.mu.Lock()
			fmt.Fprintln(logf, line)
			r.mu.Unlock()
			if m := r.observe(line); m != "" {
				errMsg = m
			}
		}
		pr.Close()
		code = 0
		if err := cmd.Wait(); err != nil {
			code = 1
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
		}
		r.mu.Lock()
		again := r.restartHTTPS && !r.stopping
		r.restartHTTPS = false
		r.mu.Unlock()
		if !again {
			break
		}
		// ESP went quiet: the same login again, over HTTPS only.
		errMsg = ""
		argv = withNoDTLS(argv)
		r.update(func(s *stateFile) { s.State, s.Since, s.Started = PhaseConnecting, nowF(), nowF() })
	}
	close(r.done)
	r.mu.Lock()
	r.logf = nil
	stopping := r.stopping
	r.mu.Unlock()

	if stopping || code == 0 {
		_ = writeStateFile(r.d, stateFile{State: PhaseOff, Since: nowF()})
	} else {
		r.update(func(s *stateFile) {
			s.State, s.Since, s.PID = PhaseFailed, nowF(), 0
			s.Detail = errMsg
			if s.Detail == "" {
				s.Detail = fmt.Sprintf("gpconnect exited with code %d", code)
			}
		})
	}
	return code
}

// observe updates the state from one output line and returns an error
// message if the line is one.
func (r *runner) observe(line string) string {
	r.mu.Lock()
	skip := r.stopping || r.restartHTTPS // the ESP connection that is ending
	fb := r.fallback
	r.mu.Unlock()
	if skip {
		return ""
	}
	isGP := strings.Contains(line, "[gpconnect]")
	if m := addressRe.FindStringSubmatch(line); m != nil {
		r.update(func(s *stateFile) { s.Address = m[1] })
		if strings.Contains(line, "ESP disabled") && !isGP {
			// No ESP to wait for: gpconnect never reports "ready" here.
			note := "disabled"
			if fb {
				note = "fallback"
			}
			r.ready("HTTPS", note, "tunnel ready over HTTPS (ESP disabled)")
		}
	}
	if !isGP {
		return ""
	}
	_, msg, _ := strings.Cut(line, "[gpconnect]")
	msg = strings.TrimSpace(msg)
	if e, ok := strings.CutPrefix(msg, "error:"); ok {
		return strings.TrimSpace(e)
	}
	if strings.Contains(msg, "HIP report") {
		r.update(func(s *stateFile) { s.HIP = true })
	}
	for _, ev := range events {
		if !strings.Contains(msg, ev.marker) {
			continue
		}
		switch {
		case ev.phase == PhaseWaiting && r.phase() == PhaseReady:
			// A periodic HIP check opens a fresh HTTPS connection, which
			// gpconnect reports as a new one when ESP never came up.
		case ev.phase == PhaseReady:
			if strings.Contains(msg, "over ESP") {
				r.ready("ESP", "", msg)
			} else {
				note := "blocked"
				if fb {
					note = "fallback"
				} else if strings.Contains(msg, "UDP could not be set up") {
					note = "udp"
				}
				r.ready("HTTPS", note, msg)
			}
		default:
			r.update(func(s *stateFile) { s.State, s.Since, s.Detail = ev.phase, nowF(), msg })
		}
		break
	}
	return ""
}

// ready marks the tunnel as carrying traffic. note says why it is on HTTPS:
// disabled (--no-dtls or by openconnect), blocked (ESP never answered), udp
// (no UDP socket), fallback (ESP went quiet and we restarted).
func (r *runner) ready(transport, note, msg string) {
	r.update(func(s *stateFile) {
		s.State, s.Since, s.Detail, s.Transport, s.Note = PhaseReady, nowF(), msg, transport, note
	})
}

// ---- the ESP watcher ----

func tunnelDevice(addr string) string {
	if out, err := exec.Command("ip", "-o", "addr", "show").Output(); err == nil && addr != "" {
		for _, l := range strings.Split(string(out), "\n") {
			f := strings.Fields(l)
			if len(f) > 3 {
				if a, _, _ := strings.Cut(f[3], "/"); a == addr {
					n, _, _ := strings.Cut(f[1], "@")
					return n
				}
			}
		}
	}
	ents, _ := os.ReadDir("/sys/class/net")
	var tuns []string
	for _, e := range ents {
		if _, err := os.Stat("/sys/class/net/" + e.Name() + "/tun_flags"); err == nil {
			tuns = append(tuns, e.Name())
		}
	}
	if len(tuns) == 1 {
		return tuns[0]
	}
	return ""
}

// counters returns (received, sent) packets of dev; ok is false if it is gone.
func counters(dev string) (rx, tx int64, ok bool) {
	rd := func(n string) (int64, bool) {
		b, err := os.ReadFile("/sys/class/net/" + dev + "/statistics/" + n)
		if err != nil {
			return 0, false
		}
		var v int64
		_, err = fmt.Sscan(string(b), &v)
		return v, err == nil
	}
	rx, ok1 := rd("rx_packets")
	tx, ok2 := rd("tx_packets")
	return rx, tx, ok1 && ok2
}

var ipv4Re = regexp.MustCompile(`\b\d+\.\d+\.\d+\.\d+\b`)

func dnsServers(dev string) []string {
	out, err := exec.Command("resolvectl", "dns", dev).Output()
	if err != nil {
		return nil
	}
	s := string(out)
	if _, after, ok := strings.Cut(s, ":"); ok {
		s = after
	}
	return ipv4Re.FindAllString(s, -1)
}

// sendDNSQuery sends one DNS query (NS of the root) to server. The answer is
// not read; the watcher looks at the tunnel's receive counter instead.
func sendDNSQuery(server, source string) {
	q := []byte{0x4a, 0x50, 0x01, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 2, 0, 1}
	d := net.Dialer{Timeout: time.Second}
	if ip := net.ParseIP(source); ip != nil {
		d.LocalAddr = &net.UDPAddr{IP: ip}
	}
	if c, err := d.Dial("udp", net.JoinHostPort(server, "53")); err == nil {
		_, _ = c.Write(q)
		c.Close()
	}
}

// watch: while ready over ESP, notice when ESP carries nothing back.
func (r *runner) watch() {
	var dev string
	var lastRX, lastTX int64
	var since time.Time
	have := false
	reset := func() { have, dev = false, "" }
	for {
		select {
		case <-r.done:
			return
		case <-time.After(sample):
		}
		r.mu.Lock()
		st, stopping, restart := r.st, r.stopping, r.restartHTTPS
		r.mu.Unlock()
		if stopping || restart || st.State != PhaseReady || st.Transport != "ESP" {
			reset()
			continue
		}
		if dev == "" {
			dev = tunnelDevice(st.Address)
		}
		if dev == "" {
			continue
		}
		rx, tx, ok := counters(dev)
		if !ok {
			dev = ""
			continue
		}
		now := time.Now()
		var q time.Duration
		if !have || rx != lastRX {
			lastRX, lastTX, since, have = rx, tx, now, true
		} else if tx-lastTX >= minTX {
			q = now.Sub(since)
		}
		if q < quiet {
			continue
		}
		if servers := dnsServers(dev); len(servers) > 0 {
			if r.answered(dev, servers, st.Address, rx) {
				have = false
				continue
			}
			q += probeWait
		} else if q < quietUnprobed {
			continue
		}
		if r.phase() != PhaseReady {
			continue
		}
		r.espQuiet(int(q.Round(time.Second) / time.Second))
		reset()
	}
}

// answered asks the VPN's DNS servers; true if any packet came back.
func (r *runner) answered(dev string, servers []string, addr string, rx int64) bool {
	for _, s := range servers[:min(2, len(servers))] {
		sendDNSQuery(s, addr)
	}
	deadline := time.Now().Add(probeWait)
	for time.Now().Before(deadline) {
		select {
		case <-r.done:
			return true
		case <-time.After(500 * time.Millisecond):
		}
		if n, _, ok := counters(dev); !ok || n != rx {
			return true
		}
	}
	return false
}

// espQuiet: ESP carried nothing back. Renew it once, then fall back to HTTPS.
func (r *runner) espQuiet(sec int) {
	if !r.renewed && r.signalTunnel(syscall.SIGUSR2) {
		r.renewed = true // openconnect reconnects: fresh keys, ESP tried again
		r.note(fmt.Sprintf("[jos vpn] ESP carried nothing back for %d s; reconnecting to renew it", sec))
		r.update(func(s *stateFile) {
			s.State, s.Since, s.Detail = PhaseReconnecting, nowF(), "ESP carried nothing back; renewing it"
		})
		return
	}
	r.note(fmt.Sprintf("[jos vpn] ESP carried nothing back for %d s; falling back to HTTPS", sec))
	r.mu.Lock()
	r.fallback, r.restartHTTPS = true, true
	r.mu.Unlock()
	r.update(func(s *stateFile) {
		s.State, s.Since, s.Fallback = PhaseReconnecting, nowF(), true
		s.Detail = "ESP carried nothing back; restarting over HTTPS"
	})
	if p, err := exec.LookPath("notify-send"); err == nil {
		_ = exec.Command(p, "-a", "GlobalProtect VPN", "VPN: ESP stopped carrying traffic",
			"Restarting over HTTPS. Confirm root in the VPN window (finger or password).").Start()
	}
	if !r.signalTunnel(syscall.SIGTERM) {
		r.mu.Lock()
		r.restartHTTPS = false
		r.mu.Unlock()
	}
}

// ---- askpass: sudo's SUDO_ASKPASS ----

// askpass waits for the TUI to write the password into a FIFO and prints it.
func askpass() int {
	d := ownDirs()
	attempt := 1
	if b, err := os.ReadFile(d.count()); err == nil {
		var n int
		if _, err := fmt.Sscan(string(b), &n); err == nil {
			attempt = n + 1
		}
	}
	_ = os.MkdirAll(d.run, 0o700)
	_ = os.WriteFile(d.count(), []byte(fmt.Sprint(attempt)), 0o600)
	_ = os.Remove(d.fifo())
	if err := syscall.Mkfifo(d.fifo(), 0o600); err != nil {
		return 1
	}
	b, _ := json.Marshal(map[string]int{"pid": os.Getpid(), "attempt": attempt})
	_ = os.WriteFile(d.request(), b, 0o600)
	cleanup := func() { _ = os.Remove(d.request()); _ = os.Remove(d.fifo()) }
	defer cleanup()
	time.AfterFunc(askpassWait, func() { cleanup(); os.Exit(1) })
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)
	go func() { <-sigs; cleanup(); os.Exit(1) }()
	f, err := os.Open(d.fifo()) // blocks until the TUI writes
	if err != nil {
		return 1
	}
	defer f.Close()
	line, _ := bufio.NewReader(f).ReadString('\n')
	fmt.Println(strings.TrimRight(line, "\n"))
	return 0
}

// runRunner is `jos vpn _run PORTAL -- ARGV...`.
func runRunner(args []string) int {
	if len(args) < 3 || args[1] != "--" {
		fmt.Fprintln(os.Stderr, "usage: jos vpn _run PORTAL -- gpconnect connect PORTAL ...")
		return 2
	}
	r := &runner{d: ownDirs(), portal: args[0], argv: args[2:]}
	return r.run()
}
