package vpn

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
	"strconv"
	"strings"
	"syscall"
	"time"
)

// dirs holds where one runner (ours or the Omarchy plugin's) keeps its files.
type dirs struct {
	run string // state.json and the askpass files, in the runtime dir
	log string // log and settings.json
}

func (d dirs) state() string        { return filepath.Join(d.run, "state.json") }
func (d dirs) fifo() string         { return filepath.Join(d.run, "askpass.fifo") }
func (d dirs) request() string      { return filepath.Join(d.run, "askpass.json") }
func (d dirs) count() string        { return filepath.Join(d.run, "askpass.count") }
func (d dirs) askpassCmd() string   { return filepath.Join(d.run, "askpass") }
func (d dirs) logFile() string      { return filepath.Join(d.log, "log") }
func (d dirs) settingsFile() string { return filepath.Join(d.log, "settings.json") }

func runtimeDir() string {
	if r := os.Getenv("XDG_RUNTIME_DIR"); r != "" {
		return r
	}
	return fmt.Sprintf("/run/user/%d", os.Getuid())
}

func stateHome() string {
	if s := os.Getenv("XDG_STATE_HOME"); s != "" {
		return s
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "state")
}

// ownDirs is where `jos vpn` keeps its files.
func ownDirs() dirs {
	return dirs{filepath.Join(runtimeDir(), "jos-vpn"), filepath.Join(stateHome(), "jos", "vpn")}
}

// pluginDirs is where the Omarchy plugin io.github.ladisk.gpconnect keeps its
// files. We read them so a tunnel started there shows up here.
func pluginDirs() dirs {
	return dirs{filepath.Join(runtimeDir(), "omarchy-gpconnect"), filepath.Join(stateHome(), "omarchy", "gpconnect")}
}

// stateFile is the runner's state file. The names match the plugin's.
type stateFile struct {
	State     string  `json:"state"`
	Portal    string  `json:"portal,omitempty"`
	PID       int     `json:"pid,omitempty"`
	Since     float64 `json:"since,omitempty"`
	Started   float64 `json:"started,omitempty"`
	Address   string  `json:"address,omitempty"`
	Transport string  `json:"transport,omitempty"`
	Note      string  `json:"transport_note,omitempty"`
	Detail    string  `json:"detail,omitempty"`
	HIP       bool    `json:"hip,omitempty"`
	Fallback  bool    `json:"fallback,omitempty"`
}

func readStateFile(path string) stateFile {
	var sf stateFile
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &sf)
	}
	return sf
}

func writeStateFile(d dirs, sf stateFile) error {
	if err := os.MkdirAll(d.run, 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(sf)
	tmp := d.state() + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, d.state())
}

func unix(f float64) time.Time {
	if f <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(f), int64((f-float64(int64(f)))*1e9))
}

func nowF() float64 { return float64(time.Now().UnixNano()) / 1e9 }

// alive reports whether pid runs and is not a zombie.
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if err := syscall.Kill(pid, 0); err != nil && err != syscall.EPERM {
		return false
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return true
	}
	i := bytes.LastIndexByte(b, ')')
	return i < 0 || i+2 >= len(b) || b[i+2] != 'Z'
}

// ---- settings: the portal and the recent ones ----

type settings struct {
	Portal string   `json:"portal"`
	Recent []string `json:"recent"`
}

const recentMax = 5

func loadSettings(d dirs) settings {
	var s settings
	if b, err := os.ReadFile(d.settingsFile()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

var portalRe = regexp.MustCompile(`^[A-Za-z0-9.-]+(:\d+)?$`)
var schemeRe = regexp.MustCompile(`(?i)^[a-z]+://`)

// CleanPortal accepts a pasted URL as well as a bare host and keeps host[:port].
func CleanPortal(text string) string {
	text = schemeRe.ReplaceAllString(strings.TrimSpace(text), "")
	host, _, _ := strings.Cut(text, "/")
	return strings.TrimSpace(host)
}

// ---- session limits from the log ----

var (
	expiresRe = regexp.MustCompile(`Session authentication will expire at \w+, (\d+ \w+ \d+ [\d:]+)`)
	idleRe    = regexp.MustCompile(`Idle timeout is (\d+) minutes`)
)

// sessionLimits reads the session expiry and the idle timeout from the log.
// The log is rewritten for every connection, so it belongs to the current one.
func sessionLimits(logPath string) (expires time.Time, idle int) {
	b, err := os.ReadFile(logPath)
	if err != nil {
		return
	}
	if m := expiresRe.FindAllSubmatch(b, -1); len(m) > 0 { // the last one wins
		if t, err := time.ParseInLocation("2 Jan 2006 15:04:05", string(m[len(m)-1][1]), time.Local); err == nil {
			expires = t
		}
	}
	if m := idleRe.FindAllSubmatch(b, -1); len(m) > 0 {
		idle, _ = strconv.Atoi(string(m[len(m)-1][1]))
	}
	return
}

// ---- processes ----

type proc struct {
	pid  int
	comm string
}

func children(pid int) []proc {
	ents, _ := os.ReadDir("/proc")
	var out []proc
	for _, e := range ents {
		n, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		l, r := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
		if l < 0 || r < l {
			continue
		}
		f := strings.Fields(string(b[r+1:]))
		if len(f) < 2 {
			continue
		}
		if pp, _ := strconv.Atoi(f[1]); pp == pid {
			out = append(out, proc{n, string(b[l+1 : r])})
		}
	}
	return out
}

func descendants(pid int) []proc {
	var out []proc
	todo := []int{pid}
	for len(todo) > 0 {
		p := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, c := range children(p) {
			out = append(out, c)
			todo = append(todo, c.pid)
		}
	}
	return out
}

// fingerNeeded returns the reader's name while our sudo waits for a finger.
// sudo holds back fprintd's prompt, so we ask fprintd over D-Bus (busctl).
func fingerNeeded(pid int) string {
	have := map[string]bool{}
	for _, p := range descendants(pid) {
		have[p.comm] = true
	}
	if !have["sudo"] || have["openconnect"] {
		return ""
	}
	bus, err := exec.LookPath("busctl")
	if err != nil {
		return ""
	}
	get := func(prop string) string {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		out, _ := exec.CommandContext(ctx, bus, "--system", "get-property", "net.reactivated.Fprint",
			"/net/reactivated/Fprint/Device/0", "net.reactivated.Fprint.Device", prop).Output()
		return strings.TrimSpace(string(out))
	}
	if get("finger-needed") != "b true" {
		return ""
	}
	name := strings.Trim(strings.TrimPrefix(get("name"), "s "), `"`)
	if name == "" {
		name = "fingerprint reader"
	}
	return name
}

// ---- the real backend ----

// ErrNoGpconnect means the gpconnect command is not installed.
var ErrNoGpconnect = errors.New("gpconnect not found")

// Sys drives the real gpconnect through a detached runner (`jos vpn _run`).
type Sys struct {
	own, plug dirs
	// askDir is the dirs whose askpass waits for a password (set by Snapshot).
	askDir dirs
	// Args are the arguments for `gpconnect connect`. JOS_VPN_ARGS overrides.
	Args string
	// SkipFinger leaves out the fprintd check (used by --status).
	SkipFinger bool
}

func NewSys() *Sys {
	args := "--webview --remember"
	if a, ok := os.LookupEnv("JOS_VPN_ARGS"); ok {
		args = a
	}
	o := ownDirs()
	return &Sys{own: o, plug: pluginDirs(), askDir: o, Args: args}
}

func findGpconnect() (string, error) {
	if p, err := exec.LookPath("gpconnect"); err == nil {
		return p, nil
	}
	if h, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(h, ".local", "bin", "gpconnect")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", ErrNoGpconnect
}

// Snapshot reads the state files; it starts and stops nothing.
func (s *Sys) Snapshot() (State, error) {
	d := s.own
	sf := readStateFile(d.state())
	if sf.State == "" || sf.State == PhaseOff || sf.State == PhaseFailed {
		// A tunnel started by the Omarchy plugin shows up here too.
		if p := readStateFile(s.plug.state()); p.State != "" && p.State != PhaseOff && p.State != PhaseFailed && alive(p.PID) {
			sf, d = p, s.plug
		}
	}
	external := d == s.plug
	if sf.State != "" && sf.State != PhaseOff && sf.State != PhaseFailed && !alive(sf.PID) {
		sf = stateFile{State: PhaseOff, Since: nowF()}
		if !external {
			_ = writeStateFile(d, sf)
		}
	}
	st := State{
		Phase: sf.State, Portal: sf.Portal, Address: sf.Address, Transport: sf.Transport, Note: sf.Note,
		Since: unix(sf.Since), Started: unix(sf.Started), HIP: sf.HIP, Detail: sf.Detail, External: external,
	}
	if st.Phase == "" {
		st.Phase = PhaseOff
	}
	if sf.Fallback && st.Note == "" {
		st.Note = "fallback"
	}

	var req struct {
		PID     int `json:"pid"`
		Attempt int `json:"attempt"`
	}
	if b, err := os.ReadFile(d.request()); err == nil {
		_ = json.Unmarshal(b, &req)
	}
	s.askDir = d
	switch {
	case req.PID > 0 && alive(req.PID) && alive(sf.PID):
		st.Phase, st.Attempt = PhasePassword, max(req.Attempt, 1)
	case st.Phase == PhaseConnecting && alive(sf.PID) && !s.SkipFinger:
		st.Reader = fingerNeeded(sf.PID)
	}
	if !st.Idle() {
		st.Expires, st.IdleMinutes = sessionLimits(d.logFile())
	}

	set := loadSettings(s.own)
	if set.Portal == "" && len(set.Recent) == 0 {
		set = loadSettings(s.plug) // first run: take over the plugin's choice
	}
	st.Recent = set.Recent
	if st.Portal == "" || st.Idle() {
		st.Portal = set.Portal
	}
	return st, nil
}

func (s *Sys) SetPortal(portal string) error {
	portal = CleanPortal(portal)
	if !portalRe.MatchString(portal) {
		return fmt.Errorf("not a portal address: %q", portal)
	}
	cur := loadSettings(s.own)
	if cur.Portal == "" && len(cur.Recent) == 0 {
		cur = loadSettings(s.plug)
	}
	recent := []string{portal}
	for _, p := range cur.Recent {
		if p != portal && len(recent) < recentMax {
			recent = append(recent, p)
		}
	}
	if err := os.MkdirAll(s.own.log, 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(settings{portal, recent})
	return os.WriteFile(s.own.settingsFile(), append(b, '\n'), 0o644)
}

// Connect starts the detached runner and returns at once.
func (s *Sys) Connect(portal string) error {
	if st, _ := s.Snapshot(); !st.Idle() {
		return errors.New("already running")
	}
	portal = CleanPortal(portal)
	if !portalRe.MatchString(portal) {
		return errors.New("no portal set: press e to enter one")
	}
	gp, err := findGpconnect()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	argv := append([]string{gp, "connect", portal}, strings.Fields(s.Args)...)
	// New session: no controlling terminal, so sudo asks through SUDO_ASKPASS,
	// and the VPN outlives this window.
	cmd := exec.Command(exe, append([]string{"vpn", "_run", portal, "--"}, argv...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := cmd.Process.Pid
	go cmd.Wait() // reap the runner if it ends while this window is open
	return writeStateFile(s.own, stateFile{State: PhaseLogin, Portal: portal, PID: pid, Since: nowF(), Started: nowF()})
}

// Disconnect sends SIGTERM to the runner, which brings the tunnel down.
func (s *Sys) Disconnect() error {
	st, _ := s.Snapshot()
	d := s.askDir
	sf := readStateFile(d.state())
	if st.Idle() || !alive(sf.PID) {
		return nil
	}
	return syscall.Kill(sf.PID, syscall.SIGTERM)
}

// SendPassword writes the password into the FIFO that askpass waits on. It
// goes through a pipe in the runtime dir (mode 0600), never an argument.
func (s *Sys) SendPassword(pw []byte) error {
	fd, err := syscall.Open(s.askDir.fifo(), syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return errors.New("nothing is waiting for a password")
	}
	defer syscall.Close(fd)
	line := append(append([]byte{}, pw...), '\n')
	_, err = syscall.Write(fd, line)
	for i := range line {
		line[i] = 0
	}
	return err
}
