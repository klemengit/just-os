package install

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// The network screen: the install downloads every package, so it needs the
// internet first. The live USB runs iwd (not NetworkManager) for Wi-Fi.

// WifiNet is one Wi-Fi network iwd sees.
type WifiNet struct {
	SSID      string
	Strength  int    // 0-100
	Sec       string // open, psk, wep or 8021x (iwd's names)
	Known     bool   // iwd has its password
	Connected bool
	path      dbus.ObjectPath
}

// Secured says whether joining it needs a password.
func (n WifiNet) Secured() bool { return n.Sec != "open" }

// SecLabel is the short name shown in the list.
func (n WifiNet) SecLabel() string {
	switch n.Sec {
	case "open":
		return "open"
	case "psk":
		return "WPA"
	case "wep":
		return "WEP"
	case "8021x":
		return "802.1X"
	}
	return n.Sec
}

// WifiState is the Wi-Fi device and the networks it sees, strongest first.
// Device is "" when there is no Wi-Fi device.
type WifiState struct {
	Device   string
	Networks []WifiNet
}

// ErrWrongPass means the network refused the password.
var ErrWrongPass = errors.New("wrong password")

// mirrorURL returns the core.db URL of the first server in a pacman mirrorlist, or "".
func mirrorURL(mirrorlist string) string {
	for _, l := range strings.Split(mirrorlist, "\n") {
		l = strings.TrimSpace(l)
		v, ok := strings.CutPrefix(l, "Server")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if v, ok = strings.CutPrefix(v, "="); !ok {
			continue
		}
		v = strings.TrimSpace(v)
		v = strings.ReplaceAll(v, "$repo", "core")
		v = strings.ReplaceAll(v, "$arch", "x86_64")
		return strings.TrimRight(v, "/") + "/core.db"
	}
	return ""
}

// Online asks an Arch mirror for the core package list: the first mirror of
// /etc/pacman.d/mirrorlist, then the Arch geo mirror. Any HTTP answer counts.
// Certificates are not checked: this only tests that the mirror can be
// reached (the live system's clock may still be wrong), pacman checks the
// packages themselves.
func (s *Sys) Online() error {
	urls := []string{"https://geo.mirror.pkgbuild.com/core/os/x86_64/core.db"}
	if b, err := os.ReadFile("/etc/pacman.d/mirrorlist"); err == nil {
		if u := mirrorURL(string(b)); u != "" && u != urls[0] {
			urls = append([]string{u}, urls...)
		}
	}
	c := &http.Client{
		Timeout:   4 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}
	var last error
	for _, u := range urls {
		req, _ := http.NewRequest(http.MethodHead, u, nil)
		resp, err := c.Do(req)
		if err == nil {
			resp.Body.Close()
			return nil
		}
		last = err
	}
	return fmt.Errorf("cannot reach an Arch mirror: %w", last)
}

// ---- iwd over D-Bus ----

const (
	iwdSvc     = "net.connman.iwd"
	iwdStation = iwdSvc + ".Station"
	iwdNetwork = iwdSvc + ".Network"
	iwdDevice  = iwdSvc + ".Device"
	agentPath  = dbus.ObjectPath("/just_os/install/agent")
)

// iwd holds the system bus connection and the agent that hands iwd the password.
type iwd struct {
	once  sync.Once
	conn  *dbus.Conn
	err   error
	mu    sync.Mutex
	pass  string
	asked bool
}

// agent is the iwd Agent: iwd calls it for the password while connecting.
type agent struct{ w *iwd }

func (a agent) Release() *dbus.Error { return nil }

func (a agent) RequestPassphrase(n dbus.ObjectPath) (string, *dbus.Error) {
	a.w.mu.Lock()
	defer a.w.mu.Unlock()
	a.w.asked = true
	if a.w.pass == "" {
		return "", dbus.NewError("net.connman.iwd.Agent.Error.Canceled", []any{"no password"})
	}
	return a.w.pass, nil
}

func (a agent) RequestPrivateKeyPassphrase(n dbus.ObjectPath) (string, *dbus.Error) {
	return "", dbus.NewError("net.connman.iwd.Agent.Error.Canceled", []any{"not supported"})
}

func (a agent) RequestUserNameAndPassword(n dbus.ObjectPath) (string, string, *dbus.Error) {
	return "", "", dbus.NewError("net.connman.iwd.Agent.Error.Canceled", []any{"not supported"})
}

func (a agent) RequestUserPassword(n dbus.ObjectPath, user string) (string, *dbus.Error) {
	return "", dbus.NewError("net.connman.iwd.Agent.Error.Canceled", []any{"not supported"})
}

func (a agent) Cancel(reason string) *dbus.Error { return nil }

func (w *iwd) bus() (*dbus.Conn, error) {
	w.once.Do(func() {
		w.conn, w.err = dbus.ConnectSystemBus()
		if w.err != nil {
			return
		}
		w.err = w.conn.Export(agent{w}, agentPath, iwdSvc+".Agent")
	})
	return w.conn, w.err
}

// register hands iwd the agent. Done before every connect: iwd forgets
// agents when it restarts.
func (w *iwd) register(c *dbus.Conn) error {
	err := c.Object(iwdSvc, "/net/connman/iwd").Call(iwdSvc+".AgentManager.RegisterAgent", 0, agentPath).Err
	var de dbus.Error
	if errors.As(err, &de) && de.Name == iwdSvc+".AlreadyExists" {
		return nil
	}
	return err
}

type managed = map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func (w *iwd) objects() (*dbus.Conn, managed, error) {
	c, err := w.bus()
	if err != nil {
		return nil, nil, fmt.Errorf("iwd is not running (%v)", err)
	}
	var objs managed
	err = c.Object(iwdSvc, "/").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objs)
	if err != nil {
		return nil, nil, fmt.Errorf("iwd: %v", err)
	}
	return c, objs, nil
}

// station returns the first device in station mode, switching it on if needed.
func (w *iwd) station() (*dbus.Conn, managed, dbus.ObjectPath, string, error) {
	c, objs, err := w.objects()
	if err != nil {
		return nil, nil, "", "", err
	}
	var paths []string
	for p, ifs := range objs {
		if _, ok := ifs[iwdDevice]; ok {
			paths = append(paths, string(p))
		}
	}
	sort.Strings(paths)
	for _, p := range paths {
		dev := objs[dbus.ObjectPath(p)][iwdDevice]
		name, _ := dev["Name"].Value().(string)
		if mode, _ := dev["Mode"].Value().(string); mode != "" && mode != "station" {
			continue
		}
		if on, _ := dev["Powered"].Value().(bool); !on {
			_ = c.Object(iwdSvc, dbus.ObjectPath(p)).SetProperty(iwdDevice+".Powered", dbus.MakeVariant(true))
		}
		return c, objs, dbus.ObjectPath(p), name, nil
	}
	return c, objs, "", "", nil
}

// strength turns iwd's signal (100 * dBm) into 0-100.
func strength(s int16) int {
	dbm := int(s) / 100
	return max(0, min(100, 2*(dbm+100)))
}

func (w *iwd) list() (WifiState, error) {
	c, objs, st, name, err := w.station()
	if err != nil || st == "" {
		return WifiState{}, err
	}
	var ordered []struct {
		P dbus.ObjectPath
		S int16
	}
	if err := c.Object(iwdSvc, st).Call(iwdStation+".GetOrderedNetworks", 0).Store(&ordered); err != nil {
		return WifiState{Device: name}, nil // powered on just now: no list yet
	}
	out := WifiState{Device: name}
	for _, o := range ordered {
		n := objs[o.P][iwdNetwork]
		if n == nil {
			continue
		}
		wn := WifiNet{Strength: strength(o.S), path: o.P}
		wn.SSID, _ = n["Name"].Value().(string)
		wn.Sec, _ = n["Type"].Value().(string)
		wn.Connected, _ = n["Connected"].Value().(bool)
		_, wn.Known = n["KnownNetwork"]
		out.Networks = append(out.Networks, wn)
	}
	return out, nil
}

func (w *iwd) scan() (WifiState, error) {
	c, _, st, _, err := w.station()
	if err != nil || st == "" {
		return WifiState{}, err
	}
	obj := c.Object(iwdSvc, st)
	if err := obj.Call(iwdStation+".Scan", 0).Err; err != nil && !strings.Contains(err.Error(), "Busy") &&
		!strings.Contains(err.Error(), "InProgress") {
		return w.list()
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); {
		time.Sleep(300 * time.Millisecond)
		v, err := obj.GetProperty(iwdStation + ".Scanning")
		if b, _ := v.Value().(bool); err != nil || !b {
			break
		}
	}
	return w.list()
}

func (w *iwd) connect(n WifiNet, password string) error {
	c, err := w.bus()
	if err != nil {
		return err
	}
	if err := w.register(c); err != nil {
		return fmt.Errorf("iwd: %v", err)
	}
	w.mu.Lock()
	w.pass, w.asked = password, false
	w.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	err = c.Object(iwdSvc, n.path).CallWithContext(ctx, iwdNetwork+".Connect", 0).Err
	w.mu.Lock()
	asked := w.asked
	w.pass = ""
	w.mu.Unlock()
	if err == nil {
		return nil
	}
	var de dbus.Error
	if errors.As(err, &de) {
		switch de.Name {
		case iwdSvc + ".Failed", iwdSvc + ".Aborted":
			if n.Secured() && (asked || n.Known) {
				return ErrWrongPass
			}
		case iwdSvc + ".NotSupported":
			return errors.New("this kind of network is not supported here")
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("no answer from the network")
	}
	return err
}

var wifi iwd

func (s *Sys) Wifi() (WifiState, error)                 { return wifi.list() }
func (s *Sys) WifiScan() (WifiState, error)             { return wifi.scan() }
func (s *Sys) WifiConnect(n WifiNet, pass string) error { return wifi.connect(n, pass) }
