package install

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// fakeNet is the demo backend without the waits, offline until a Wi-Fi
// network is joined with the right password.
type fakeNet struct {
	Demo
	online  bool
	joined  string
	connErr error
}

func (f *fakeNet) Online() error {
	if !f.online {
		return errors.New("offline")
	}
	return nil
}

func (f *fakeNet) WifiScan() (WifiState, error) {
	return WifiState{Device: "wlan0", Networks: []WifiNet{
		{SSID: "Home", Strength: 80, Sec: "psk"},
		{SSID: "Cafe", Strength: 50, Sec: "open"},
	}}, nil
}

func (f *fakeNet) WifiConnect(n WifiNet, pass string) error {
	if f.connErr != nil {
		return f.connErr
	}
	if n.Secured() && pass != "rightpass" {
		return ErrWrongPass
	}
	f.joined, f.online = n.SSID, true
	return nil
}

// drive runs a command and feeds what it returns back into the model,
// skipping the animation ticks.
func drive(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil, tickMsg, pfMsg:
	case tea.BatchMsg:
		for _, c := range msg {
			drive(m, c)
		}
	default:
		_, next := m.Update(msg)
		drive(m, next)
	}
}

func press(m *Model, keys ...string) {
	for _, k := range keys {
		var kp tea.KeyPressMsg
		switch k {
		case "enter":
			kp = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "tab":
			kp = tea.KeyPressMsg{Code: tea.KeyTab}
		case "esc":
			kp = tea.KeyPressMsg{Code: tea.KeyEscape}
		default:
			for _, r := range k {
				_, cmd := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
				drive(m, cmd)
			}
			continue
		}
		_, cmd := m.Update(kp)
		drive(m, cmd)
	}
}

func newNetModel(t *testing.T, be Backend) *Model {
	t.Helper()
	m := New(be, false, time.Now())
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	return m
}

func screen(m *Model) string { return ansi.Strip(m.Render(90, 30)) }

func TestNetOnlineSkips(t *testing.T) {
	m := newNetModel(t, &fakeNet{online: true})
	drive(m, m.Init())
	if m.step != stDisk {
		t.Fatalf("online: still on step %d\n%s", m.step, screen(m))
	}
}

func TestNetWifi(t *testing.T) {
	f := &fakeNet{}
	m := newNetModel(t, f)
	drive(m, m.Init())
	if m.step != stNet || m.np != npList {
		t.Fatalf("offline: step %d phase %d", m.step, m.np)
	}
	s := screen(m)
	if !strings.Contains(s, "Home") || !strings.Contains(s, "2 networks") {
		t.Fatalf("list:\n%s", s)
	}
	press(m, "enter", "short", "enter")
	if !strings.Contains(screen(m), "8 to 63") {
		t.Fatalf("short password:\n%s", screen(m))
	}
	m.npw = nil
	press(m, "wrongpass", "enter")
	if m.np != npPass || !strings.Contains(screen(m), "Wrong password for Home") {
		t.Fatalf("wrong password:\n%s", screen(m))
	}
	if strings.Contains(screen(m), "wrongpass") {
		t.Fatal("password shown")
	}
	press(m, "rightpass", "tab")
	if !strings.Contains(screen(m), "rightpass") {
		t.Fatalf("tab does not show the password:\n%s", screen(m))
	}
	press(m, "enter")
	if f.joined != "Home" || m.step != stDisk {
		t.Fatalf("joined %q, step %d\n%s", f.joined, m.step, screen(m))
	}
}

func TestNetErrors(t *testing.T) {
	f := &fakeNet{connErr: errors.New("no answer from the network")}
	m := newNetModel(t, f)
	drive(m, m.Init())
	press(m, "j", "enter")
	if m.np != npList || !strings.Contains(screen(m), "Could not connect to Cafe") {
		t.Fatalf("connect error:\n%s", screen(m))
	}
	press(m, "s")
	if m.step != stDisk {
		t.Fatalf("s does not skip: step %d", m.step)
	}
}

func TestMirrorURL(t *testing.T) {
	ml := "# comment\n#Server = https://x/$repo\nServer = https://mirror.example/arch/$repo/os/$arch\n"
	if got := mirrorURL(ml); got != "https://mirror.example/arch/core/os/x86_64/core.db" {
		t.Error(got)
	}
	if mirrorURL("# none\n") != "" {
		t.Error("empty list")
	}
}
