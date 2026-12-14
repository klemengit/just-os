package wifi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func writeCA(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProfileEnterprise(t *testing.T) {
	ca := writeCA(t)
	p, err := profile(Network{SSID: "eduroam", Sec: SecEnterprise}, Creds{Password: "pw", Ent: &Enterprise{
		Identity: "me@x.si", Anonymous: "anonymous@x.si", CAFile: ca, Domain: "radius.x.si"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := p["802-11-wireless-security"]["key-mgmt"].Value(); v != "wpa-eap" {
		t.Errorf("key-mgmt = %v", v)
	}
	if _, ok := p["802-11-wireless-security"]["psk"]; ok {
		t.Error("the password must not be stored as a psk")
	}
	x := p["802-1x"]
	for k, want := range map[string]string{"identity": "me@x.si", "anonymous-identity": "anonymous@x.si",
		"password": "pw", "phase2-auth": "mschapv2", "domain-suffix-match": "radius.x.si"} {
		if v := x[k].Value(); v != want {
			t.Errorf("%s = %v, want %s", k, v, want)
		}
	}
	if v := x["eap"].Value().([]string); len(v) != 1 || v[0] != "peap" {
		t.Errorf("eap = %v", v)
	}
	if v := string(x["ca-cert"].Value().([]byte)); v != "file://"+ca+"\x00" {
		t.Errorf("ca-cert = %q", v)
	}
	if _, ok := x["system-ca-certs"]; ok {
		t.Error("system CAs must be off when a CA file is given")
	}
}

func TestProfileServerOnlyUsesSystemCAs(t *testing.T) {
	p, err := profile(Network{Sec: SecEnterprise}, Creds{Password: "pw", Ent: &Enterprise{Identity: "me", Domain: "x.si"}})
	if err != nil || p["802-1x"]["system-ca-certs"].Value() != true {
		t.Errorf("system-ca-certs = %v, err %v", p["802-1x"]["system-ca-certs"], err)
	}
}

func TestProfilePasswordNetworks(t *testing.T) {
	for _, c := range []struct {
		sec       Sec
		mgmt, key string
	}{{SecWEP, "none", "wep-key0"}, {SecWPA2, "wpa-psk", "psk"}, {SecWPA3, "sae", "psk"}} {
		p, err := profile(Network{Sec: c.sec}, Creds{Password: "secret123"})
		s := p["802-11-wireless-security"]
		if err != nil || s["key-mgmt"].Value() != c.mgmt || s[c.key].Value() != "secret123" {
			t.Errorf("%v: %v, err %v", c.sec, s, err)
		}
	}
	if p, _ := profile(Network{Sec: SecOpen}, Creds{}); p["802-11-wireless-security"] != nil {
		t.Error("open networks have no security section")
	}
}

func TestCAPath(t *testing.T) {
	ca := writeCA(t)
	t.Setenv("HOME", filepath.Dir(ca))
	if p, err := caPath("~/ca.pem"); err != nil || p != ca {
		t.Errorf("caPath(~) = %q, %v", p, err)
	}
	bad := filepath.Join(t.TempDir(), "bad.pem")
	os.WriteFile(bad, []byte("hello"), 0o600)
	for _, p := range []string{"ca.pem", "/nonexistent/ca.pem", bad} {
		if _, err := caPath(p); err == nil {
			t.Errorf("caPath(%q) accepted", p)
		}
	}
}

// ---- the form, on the demo backend ----

func formModel(t *testing.T, ssid string) *Model {
	t.Helper()
	d := NewDemo()
	d.delay = 0
	st, _ := d.Snapshot()
	m := New(d, st, time.Now())
	for i, n := range st.Networks {
		if n.SSID == ssid {
			m.cur = i
		}
	}
	return m
}

func press(m *Model, keys ...rune) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		_, cmd = m.Update(tea.KeyPressMsg{Code: k})
	}
	return cmd
}

func typeText(m *Model, s string) {
	for _, r := range s {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestFormConnects(t *testing.T) {
	m := formModel(t, "FS")
	press(m, tea.KeyEnter)
	if m.mode != modeEnterprise {
		t.Fatal("Enter on a new 802.1X network must open the form")
	}
	typeText(m, "me q")
	press(m, tea.KeyTab)
	typeText(m, "wrong")
	if out := m.Render(72, 22); strings.Contains(out, "wrong") || !strings.Contains(out, "•••••") {
		t.Error("the password must be hidden")
	}
	press(m, tea.KeyEnter)
	if m.mode != modeEnterprise || !m.ent.warned {
		t.Fatal("an unverified server needs a second Enter")
	}
	typeText(m, "x")
	if m.ent.warned {
		t.Error("an edit must bring the warning back")
	}
	press(m, tea.KeyEnter, tea.KeyEnter)
	if m.mode != modeList || m.connecting != "FS" {
		t.Fatalf("mode %v, connecting %q", m.mode, m.connecting)
	}

	// a rejected login keeps the form, a good one drops it
	m.Update(connMsg{"FS", ErrLogin})
	press(m, tea.KeyEnter)
	if m.ent.text[entUser] != "me q" {
		t.Errorf("form lost its content: %q", m.ent.text[entUser])
	}
	m.Update(connMsg{"FS", nil})
	if m.ent != nil {
		t.Error("the password must not stay in memory after connecting")
	}
}

func TestFormChecks(t *testing.T) {
	f := &entForm{ssid: "eduroam"}
	f.text[entUser], f.text[entPassword] = "me", "pw"
	if f.check() == "" {
		t.Error("eduroam without @domain accepted")
	}
	f.text[entUser] = "me@x.si"
	if e := f.check(); e != "" {
		t.Error(e)
	}
	f.text[entCA] = "/nonexistent"
	if f.check() == "" || f.cur != entCA {
		t.Error("a missing CA file must be reported on its field")
	}
}

func TestFormMethod(t *testing.T) {
	m := formModel(t, "FS")
	press(m, tea.KeyEnter, tea.KeyTab, tea.KeyTab, tea.KeyRight)
	if got := entMethods[m.ent.login().Ent.Method].eap; got != "ttls" {
		t.Errorf("method = %s", got)
	}
	press(m, tea.KeyLeft, tea.KeyLeft)
	if m.ent.method != len(entMethods)-1 {
		t.Errorf("left must wrap, got %d", m.ent.method)
	}
}

func TestFormShortWindowFollowsField(t *testing.T) {
	m := formModel(t, "FS")
	press(m, tea.KeyEnter)
	for i := range entFields {
		if !strings.Contains(m.Render(40, 10), entLabels[i]) {
			t.Errorf("%s is not visible", entLabels[i])
		}
		press(m, tea.KeyTab)
	}
}

func TestFormErrorStaysWithItsField(t *testing.T) {
	m := formModel(t, "FS")
	press(m, tea.KeyEnter, tea.KeyEnter)
	if m.ent.err == "" {
		t.Fatal("an empty username must be reported")
	}
	press(m, tea.KeyTab)
	if m.ent.err != "" {
		t.Error("the error moved to the next field")
	}
}

// The password must never go to another network than the one it was typed for.
func TestFormClosesWhenNetworkVanishes(t *testing.T) {
	m := formModel(t, "FS")
	press(m, tea.KeyEnter)
	st := m.st
	st.Networks = nil
	for _, n := range m.st.Networks {
		if n.SSID != "FS" {
			st.Networks = append(st.Networks, n)
		}
	}
	m.Update(snapMsg{st: st})
	if m.mode != modeList {
		t.Error("the form must close when its network is gone")
	}
}
