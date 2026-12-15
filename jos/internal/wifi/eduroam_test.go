package wifi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func derCert(t *testing.T, cn string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// eapXML builds a made-up eap-config.
func eapXML(methods ...string) string {
	return `<?xml version="1.0"?><EAPIdentityProviderList xmlns="urn:ietf:params:xml:ns:yang:ietf-eap-metadata">
<EAPIdentityProvider ID="uni.example"><AuthenticationMethods>` + strings.Join(methods, "") +
		`</AuthenticationMethods></EAPIdentityProvider></EAPIdentityProviderList>`
}

func authXML(outer int, inner string, cas []string, ids []string, extra string) string {
	s := fmt.Sprintf(`<AuthenticationMethod><EAPMethod><Type>%d</Type></EAPMethod><ServerSideCredential>`, outer)
	for _, c := range cas {
		s += `<CA format="X.509" encoding="base64">` + c + `</CA>`
	}
	for _, id := range ids {
		s += `<ServerID>` + id + `</ServerID>`
	}
	return s + `</ServerSideCredential><ClientSideCredential>` + extra + `</ClientSideCredential>` + inner + `</AuthenticationMethod>`
}

const (
	innerMSCHAP = `<InnerAuthenticationMethod><EAPMethod><Type>26</Type></EAPMethod></InnerAuthenticationMethod>`
	innerPAP    = `<InnerAuthenticationMethod><NonEAPAuthMethod><Type>1</Type></NonEAPAuthMethod></InnerAuthenticationMethod>`
)

type fakeEdu struct {
	*httptest.Server
	hits map[string]int
	eap  map[string]string
}

func newFakeEdu(t *testing.T, ca1, ca2 []byte) *fakeEdu {
	t.Helper()
	f := &fakeEdu{hits: map[string]int{}, eap: map[string]string{}}
	mux := http.NewServeMux()
	f.Server = httptest.NewTLSServer(mux)
	t.Cleanup(f.Close)
	u := f.URL

	f.eap["peap"] = eapXML(authXML(25, innerMSCHAP, []string{b64(ca1)}, []string{"radius.uni.si"},
		`<OuterIdentity>anonymous@uni.si</OuterIdentity><InnerIdentitySuffix>uni.si</InnerIdentitySuffix>`))
	f.eap["ttls"] = eapXML(
		authXML(13, ``, nil, nil, ``), // EAP-TLS comes first and is skipped
		authXML(21, innerPAP, []string{"\n" + b64(ca1) + "\n", b64(ca2), b64(ca1)}, []string{"a.uni.si", "b.uni.si", "a.uni.si"}, ``))
	f.eap["tls"] = eapXML(authXML(13, ``, nil, nil, ``))
	f.eap["garbage"] = eapXML(authXML(25, innerMSCHAP, []string{b64([]byte("not a certificate"))}, nil, ``))
	f.eap["notxml"] = "<html>"

	for k, v := range f.eap {
		mux.HandleFunc("/eap/"+k, func(w http.ResponseWriter, r *http.Request) { f.hits[k]++; fmt.Fprint(w, v) })
	}
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.invalid/eap", http.StatusFound)
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("x", maxEapConfig+10)))
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	})
	mux.HandleFunc("/v3/discovery.json", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Method != "GET" {
			http.Error(w, "unexpected request", 400)
		}
		ep := func(k string) string { return u + "/eap/" + k }
		prov := []map[string]any{
			{"id": "cat_idp_1", "country": "SI", "name": []map[string]string{{"display": "University of Ljubljana", "lang": "en"}, {"display": "Univerza v Ljubljani", "lang": "sl"}},
				"profiles": []map[string]any{
					{"id": "cat_profile_1", "name": []map[string]string{{"display": "Staff", "lang": "en"}}, "type": "eap-config", "eapconfig_endpoint": ep("peap")},
					{"id": "cat_profile_2", "name": "Guests", "type": "eap-config", "eapconfig_endpoint": ep("ttls")},
				}},
			{"id": "cat_idp_2", "country": "SI", "name": []map[string]string{{"display": "Univerza v Mariboru", "lang": "sl"}, {"display": "University of Maribor", "lang": "en"}},
				"profiles": []map[string]any{{"id": 7, "type": "eap-config", "eapconfig_endpoint": ep("ttls")}}},
			{"id": "cat_idp_3", "country": "HR", "name": []map[string]string{{"display": "Sveučilište u Zagrebu", "lang": "hr"}},
				"profiles": []map[string]any{{"id": "p", "type": "webview", "webview_endpoint": "https://login.example/start"}}},
			{"id": "cat_idp_4", "country": "AT", "name": []map[string]string{{"display": "Tech\x1b[31m U‮Wien\x07", "lang": "de"}},
				"profiles": []map[string]any{{"id": "p", "type": "letswifi", "letswifi_endpoint": u}}},
			{"id": "cat_idp_5", "country": "DE", "name": []map[string]string{{"display": "Broken cert uni", "lang": "en"}},
				"profiles": []map[string]any{{"id": "p", "type": "eap-config", "eapconfig_endpoint": ep("garbage")}}},
			{"id": "cat_idp_6", "country": "DE", "name": []map[string]string{{"display": "Tls only uni", "lang": "en"}},
				"profiles": []map[string]any{{"id": "p", "type": "eap-config", "eapconfig_endpoint": ep("tls")}}},
			{"id": "cat_idp_7", "country": "DE", "name": []map[string]string{{"display": "Redirect uni", "lang": "en"}},
				"profiles": []map[string]any{{"id": "p", "type": "eap-config", "eapconfig_endpoint": u + "/redirect"}}},
		}
		json.NewEncoder(w).Encode(map[string]any{dirKey: map[string]any{"apps": []any{}, "seq": 1, "providers": prov}})
	})
	return f
}

func (f *fakeEdu) edu() *Eduroam {
	return newEduroamFor(f.URL+"/v3/discovery.json", f.Client().Transport)
}

func TestSearchFoldsCaseAndAccents(t *testing.T) {
	ca := derCert(t, "ca")
	f := newFakeEdu(t, ca, ca)
	list, err := f.edu().Directory(t.Context())
	if err != nil || len(list) != 7 {
		t.Fatalf("%d institutions, %v", len(list), err)
	}
	names := func(q string) string {
		var s []string
		for _, i := range Search(list, q) {
			s = append(s, list[i].Name)
		}
		return strings.Join(s, "|")
	}
	if got := names("ljubljana"); got != "University of Ljubljana" {
		t.Errorf("english name: %q", got)
	}
	if got := names("UNIVERZA v mari"); got != "University of Maribor" {
		t.Errorf("slovene name, case: %q", got)
	}
	if got := names("zagrebu sveucilis"); got != "Sveučilište u Zagrebu" {
		t.Errorf("accents: %q", got)
	}
	if got := names("sveučilište"); got == "" {
		t.Error("accents in the query must work too")
	}
	if got := names("nothing here"); got != "" {
		t.Errorf("no match expected: %q", got)
	}
	if n := len(Search(list, "")); n != 7 {
		t.Errorf("an empty query shows all, got %d", n)
	}
}

func TestDirectoryCleansNames(t *testing.T) {
	ca := derCert(t, "ca")
	list, _ := newFakeEdu(t, ca, ca).edu().Directory(t.Context())
	for _, in := range list {
		for _, r := range in.Name {
			if r < ' ' || r == 0x202e {
				t.Errorf("name %q has a control character", in.Name)
			}
		}
		if strings.Contains(in.Name, "Tech") && in.Name != "Tech[31m UWien" {
			t.Errorf("cleaned name = %q", in.Name)
		}
	}
	if got := Clean("a\x1b[2Jb‮\n\tc"); got != "a[2Jb c" {
		t.Errorf("Clean = %q", got)
	}
}

func TestParseEapConfig(t *testing.T) {
	ca1, ca2 := derCert(t, "one"), derCert(t, "two")
	f := newFakeEdu(t, ca1, ca2)
	e := f.edu()

	c, err := e.Profile(t.Context(), IdProfile{Type: "eap-config", EapURL: f.URL + "/eap/peap"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Method != 0 || c.Domain != "radius.uni.si" || c.Anonymous != "anonymous@uni.si" || c.UserHint != "user@uni.si" || len(c.CAs) != 1 {
		t.Errorf("PEAP: %+v", c)
	}

	c, err = e.Profile(t.Context(), IdProfile{Type: "eap-config", EapURL: f.URL + "/eap/ttls"})
	if err != nil {
		t.Fatal(err)
	}
	if entMethods[c.Method].label != "TTLS, PAP" || c.Domain != "a.uni.si;b.uni.si" || len(c.CAs) != 2 || c.Anonymous != "" || c.UserHint != "" {
		t.Errorf("TTLS: %+v", c)
	}

	_, err = e.Profile(t.Context(), IdProfile{Type: "eap-config", EapURL: f.URL + "/eap/tls"})
	if err == nil || !strings.Contains(err.Error(), "EAP-TLS") {
		t.Errorf("EAP-TLS must be refused clearly: %v", err)
	}
	if _, err = e.Profile(t.Context(), IdProfile{Type: "eap-config", EapURL: f.URL + "/eap/garbage"}); err != errBadCert {
		t.Errorf("garbage certificate: %v", err)
	}
	if _, err = e.Profile(t.Context(), IdProfile{Type: "eap-config", EapURL: f.URL + "/eap/notxml"}); err == nil {
		t.Error("broken XML accepted")
	}
	for _, p := range []IdProfile{{Type: "webview", WebURL: "https://login.example/start"}, {Type: "letswifi", EapURL: f.URL}, {Type: "eap-config"}} {
		if _, err := e.Profile(t.Context(), p); err == nil {
			t.Errorf("profile %+v accepted", p)
		}
	}
	if err := (IdProfile{Type: "webview", WebURL: "https://login.example/start"}).usable(); !strings.Contains(err.Error(), "https://login.example/start") {
		t.Errorf("the address of a web profile must be shown: %v", err)
	}
}

func TestDownloadLimitsAndHTTPS(t *testing.T) {
	ca := derCert(t, "ca")
	f := newFakeEdu(t, ca, ca)
	e := f.edu()
	if _, err := e.Profile(t.Context(), IdProfile{Type: "eap-config", EapURL: f.URL + "/big"}); err != errTooBig {
		t.Errorf("too big: %v", err)
	}
	if _, err := e.Profile(t.Context(), IdProfile{Type: "eap-config", EapURL: f.URL + "/redirect"}); err != errRedirect {
		t.Errorf("redirect to http: %v", err)
	}
	plain := strings.Replace(f.URL, "https://", "http://", 1)
	if _, err := e.Profile(t.Context(), IdProfile{Type: "eap-config", EapURL: plain + "/eap/peap"}); err != errScheme {
		t.Errorf("http address: %v", err)
	}
	if _, err := newEduroamFor(plain+"/v3/discovery.json", nil).Directory(t.Context()); err != errScheme {
		t.Errorf("http directory: %v", err)
	}
	e.Timeout = 150 * time.Millisecond
	if _, err := e.Profile(t.Context(), IdProfile{Type: "eap-config", EapURL: f.URL + "/slow"}); err == nil || !strings.Contains(err.Error(), "in time") {
		t.Errorf("timeout: %v", err)
	}
}

func TestOffline(t *testing.T) {
	ca := derCert(t, "ca")
	f := newFakeEdu(t, ca, ca)
	e := f.edu()
	f.Close() // nothing listens any more
	if _, err := e.Directory(t.Context()); err != errOffline {
		t.Errorf("offline: %v", err)
	}
	if got := errOffline.Error(); strings.Count(got, ". ") != 0 || !strings.HasSuffix(got, ".") {
		t.Errorf("one plain sentence expected: %q", got)
	}
}

func TestSaveCAs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "eduroam")
	a, b := derCert(t, "a"), derCert(t, "b")
	p1, err := saveCAs(dir, "Univerza v Ljubljani", [][]byte{a, b})
	if err != nil || filepath.Base(p1) != "univerza-v-ljubljani.pem" {
		t.Fatalf("%q, %v", p1, err)
	}
	if p, _ := saveCAs(dir, "Univerza v Ljubljani", [][]byte{a, b}); p != p1 {
		t.Errorf("same content must reuse the file: %q", p)
	}
	before, _ := os.ReadFile(p1)
	p2, err := saveCAs(dir, "Univerza v Ljubljani", [][]byte{b})
	if err != nil || p2 == p1 || filepath.Base(p2) != "univerza-v-ljubljani-2.pem" {
		t.Errorf("different content needs a new name: %q, %v", p2, err)
	}
	if after, _ := os.ReadFile(p1); string(after) != string(before) {
		t.Error("an existing file was changed")
	}
	// a bundle passes the form's own check
	if _, err := caPath(p1); err != nil {
		t.Errorf("caPath: %v", err)
	}
	if strings.Count(string(before), "BEGIN CERTIFICATE") != 2 {
		t.Error("both certificates belong in one file")
	}
	if _, err := saveCAs(dir, "x", [][]byte{[]byte("junk")}); err == nil {
		t.Error("garbage saved")
	}
	if slug("../../Ünï/ évil!") != "uni-evil" || slug("") != "eduroam" {
		t.Errorf("slug: %q", slug("../../Ünï/ évil!"))
	}
}

// ---- through the form ----

// drain runs a command and feeds the find messages it returns back to the model.
func drain(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			drain(m, c)
		}
	case dirMsg, profMsg:
		_, next := m.Update(msg)
		drain(m, next)
	}
}

func pressKey(m *Model, s string) tea.Cmd {
	var k tea.KeyPressMsg
	switch s {
	case "ctrl+f":
		k = tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl}
	case "down":
		k = tea.KeyPressMsg{Code: tea.KeyDown}
	case "enter":
		k = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		k = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "backspace":
		k = tea.KeyPressMsg{Code: tea.KeyBackspace}
	}
	_, cmd := m.Update(k)
	return cmd
}

func finderModel(t *testing.T, f *fakeEdu) *Model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	m := formModel(t, "eduroam")
	for i := range m.st.Networks {
		m.st.Networks[i].Saved = false // a new login, so Enter opens the form
	}
	m.fin = f.edu()
	m.be = struct{ Backend }{m.be} // hides the demo's own certificate folder
	press(m, tea.KeyEnter)
	if m.mode != modeEnterprise {
		t.Fatal("no form")
	}
	return m
}

func TestFindFillsForm(t *testing.T) {
	ca1, ca2 := derCert(t, "one"), derCert(t, "two")
	m := finderModel(t, newFakeEdu(t, ca1, ca2))
	if !strings.Contains(m.Render(72, 22), "^f") {
		t.Error("the key must be visible in the eduroam form")
	}
	m.ent.text[entUser], m.ent.text[entPassword] = "me@uni.si", "secret"

	drain(m, pressKey(m, "ctrl+f"))
	if m.mode != modeFind || m.find.step != findPick {
		t.Fatalf("mode %v, step %v", m.mode, m.find)
	}
	typeText(m, "ljubljana")
	if out := m.Render(72, 22); !strings.Contains(out, "University of Ljubljana") || strings.Contains(out, "Maribor") {
		t.Errorf("search does not filter:\n%s", out)
	}
	drain(m, pressKey(m, "enter")) // two profiles: pick the second
	if m.find == nil || m.find.step != findProfiles {
		t.Fatal("several profiles must be offered")
	}
	if out := m.Render(72, 22); !strings.Contains(out, "Staff") || !strings.Contains(out, "Guests") {
		t.Errorf("profiles not shown:\n%s", out)
	}
	pressKey(m, "down")
	drain(m, pressKey(m, "enter"))

	if m.mode != modeEnterprise || m.find != nil {
		t.Fatalf("back in the form expected, mode %v", m.mode)
	}
	f := m.ent
	if entMethods[f.method].label != "TTLS, PAP" || f.text[entServer] != "a.uni.si;b.uni.si" {
		t.Errorf("method %d, server %q", f.method, f.text[entServer])
	}
	if f.text[entUser] != "me@uni.si" || f.text[entPassword] != "secret" {
		t.Error("username and password must stay")
	}
	home, _ := os.UserHomeDir()
	if f.text[entCA] != "~/.config/eduroam/university-of-ljubljana-guests.pem" {
		t.Errorf("CA = %q", f.text[entCA])
	}
	if _, err := os.Stat(filepath.Join(home, ".config/eduroam/university-of-ljubljana-guests.pem")); err != nil {
		t.Error(err)
	}
	if e := f.check(); e != "" {
		t.Errorf("the filled form must pass its own check: %s", e)
	}
	if !strings.Contains(m.statusLine(), "Filled in") {
		t.Errorf("status = %q", m.statusLine())
	}
}

func TestFindSingleProfileHint(t *testing.T) {
	ca := derCert(t, "one")
	f := newFakeEdu(t, ca, ca)
	m := finderModel(t, f)
	m.ent.text[entCA] = "" // nothing yet
	drain(m, pressKey(m, "ctrl+f"))
	typeText(m, "mariboru") // Slovene name only; one profile goes straight on
	drain(m, pressKey(m, "enter"))
	if m.mode != modeEnterprise || m.ent.text[entServer] == "" {
		t.Fatalf("mode %v, form %+v", m.mode, m.ent.text)
	}
	// PEAP profile of the first institution shows the suffix hint
	drain(m, pressKey(m, "ctrl+f"))
	for range "mariboru" {
		pressKey(m, "backspace")
	}
	typeText(m, "ljubljana")
	drain(m, pressKey(m, "enter"))
	drain(m, pressKey(m, "enter"))
	m.ent.cur = entUser
	if out := m.Render(80, 22); !strings.Contains(out, "user@uni.si") {
		t.Errorf("hint missing:\n%s", out)
	}
	if m.ent.text[entAnon] != "anonymous@uni.si" || m.ent.method != 0 {
		t.Errorf("anonymous %q method %d", m.ent.text[entAnon], m.ent.method)
	}
	// the directory is downloaded once
	if m.dir == nil {
		t.Error("the directory should stay loaded")
	}
}

func TestFindErrors(t *testing.T) {
	ca := derCert(t, "ca")
	f := newFakeEdu(t, ca, ca)
	m := finderModel(t, f)
	drain(m, pressKey(m, "ctrl+f"))
	try := func(q string) string {
		for range 40 {
			pressKey(m, "backspace")
		}
		typeText(m, q)
		drain(m, pressKey(m, "enter"))
		if m.find == nil {
			t.Fatalf("%s: the picker closed", q)
		}
		return m.find.err
	}
	for q, want := range map[string]string{
		"zagrebu":  "https://login.example/start",
		"wien":     "browser",
		"broken":   "certificate",
		"tls only": "EAP-TLS",
		"redirect": "not https",
	} {
		if got := try(q); !strings.Contains(got, want) {
			t.Errorf("%s: error %q, want %q", q, got, want)
		}
	}
	if m.mode != modeFind || m.find.step != findPick {
		t.Error("an error must leave the picker open")
	}
	if m.ent.text[entServer] != "" {
		t.Error("a failed profile must not change the form")
	}
	// nothing is written for a refused certificate
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(filepath.Join(home, ".config/eduroam")); err == nil {
		t.Error("a CA directory was created for nothing")
	}
}

func TestFindOfflineAndEscape(t *testing.T) {
	ca := derCert(t, "ca")
	f := newFakeEdu(t, ca, ca)
	m := finderModel(t, f)
	m.fin = f.edu()
	f.Close()
	drain(m, pressKey(m, "ctrl+f"))
	if m.mode != modeEnterprise || !strings.Contains(m.status, "No internet connection") {
		t.Errorf("mode %v, status %q", m.mode, m.status)
	}

	// Esc at every step leaves the picker and the form as it was
	f2 := newFakeEdu(t, ca, ca)
	m = finderModel(t, f2)
	pressKey(m, "ctrl+f") // download started, not delivered
	if m.find.step != findLoad || !m.busy() {
		t.Fatal("loading expected")
	}
	pressKey(m, "esc")
	if m.mode != modeEnterprise || m.find != nil {
		t.Error("Esc while loading")
	}
	m.Update(dirMsg{gen: 1, list: []Institution{{Name: "late"}}}) // a late answer is ignored
	if m.dir != nil || m.mode != modeEnterprise {
		t.Error("a late answer after Esc must be ignored")
	}
	drain(m, pressKey(m, "ctrl+f"))
	pressKey(m, "esc")
	if m.mode != modeEnterprise {
		t.Error("Esc in the list")
	}
	drain(m, pressKey(m, "ctrl+f"))
	typeText(m, "ljubljana")
	drain(m, pressKey(m, "enter"))
	pressKey(m, "esc")
	if m.mode != modeEnterprise || m.ent.text[entServer] != "" {
		t.Error("Esc at the profiles")
	}
	pressKey(m, "esc")
	if m.mode != modeList {
		t.Error("a second Esc closes the form as before")
	}
}

func TestFindDemo(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := formModel(t, "FS")
	press(m, tea.KeyEnter)
	drain(m, pressKey(m, "ctrl+f"))
	typeText(m, "ljublj")
	drain(m, pressKey(m, "enter"))
	drain(m, pressKey(m, "enter"))
	if m.mode != modeEnterprise || m.ent.text[entServer] == "" || !strings.HasPrefix(m.ent.text[entCA], "/") {
		t.Errorf("demo: mode %v, %+v", m.mode, m.ent.text)
	}
	if h, _ := os.UserHomeDir(); strings.HasPrefix(m.ent.text[entCA], h) {
		t.Error("the demo must not write into the home folder")
	}
	os.Remove(m.ent.text[entCA])
}

func TestFindShortWindow(t *testing.T) {
	ca := derCert(t, "ca")
	m := finderModel(t, newFakeEdu(t, ca, ca))
	drain(m, pressKey(m, "ctrl+f"))
	if out := m.Render(40, 10); !strings.Contains(out, "Institution") {
		t.Errorf("search field hidden:\n%s", out)
	}
}
