package wifi

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Finding an institution's eduroam settings: the public directory of the
// geteduroam service lists the institutions, each with profiles; a profile
// has an eap-config file (XML) with the server name, the CA certificates and
// the login method. Everything downloaded is untrusted text.

const (
	// DirectoryURL is the list of institutions.
	DirectoryURL = "https://discovery.eduroam.app/v3/discovery.json"

	dirKey       = "http://letswifi.app/discovery#v3"
	maxDirectory = 20 << 20 // the real one is about 3 MB
	maxEapConfig = 1 << 20
)

var (
	errOffline = errors.New("No internet connection: connect a cable, a phone hotspot or another Wi-Fi first.")
	errTooBig  = errors.New("The answer is too large, refused.")
	errScheme  = errors.New("An address that is not https was refused.")
)

// Institution is one entry of the directory.
type Institution struct {
	ID       string
	Name     string   // the one shown
	Names    []string // all languages
	Country  string
	Profiles []IdProfile

	hay string // folded names, for searching
}

// IdProfile is one way to log in at an institution.
type IdProfile struct {
	ID     string
	Name   string // may be empty
	Type   string
	EapURL string
	WebURL string
}

// EapConfig is what the form needs from a profile.
type EapConfig struct {
	Method    int // index into entMethods
	Domain    string
	Anonymous string
	UserHint  string   // user@suffix, when the institution says how names look
	CAs       [][]byte // DER
}

// Finder gets the institutions and their settings. Eduroam is the real one;
// the demo backend has its own.
type Finder interface {
	Directory(ctx context.Context) ([]Institution, error)
	Profile(ctx context.Context, p IdProfile) (EapConfig, error)
}

// Eduroam downloads from the public service over https.
type Eduroam struct {
	DirURL  string
	Timeout time.Duration // per download
	HC      *http.Client
}

func NewEduroam() *Eduroam { return &Eduroam{DirURL: DirectoryURL} }

// newEduroamFor is for tests: a client that trusts the given transport.
func newEduroamFor(dirURL string, rt http.RoundTripper) *Eduroam {
	return &Eduroam{DirURL: dirURL, HC: &http.Client{Transport: rt}}
}

var errRedirect = errors.New("A redirect to an address that is not https was refused.")

func (e *Eduroam) client() *http.Client {
	var c http.Client
	if e.HC != nil {
		c = *e.HC
	}
	c.Timeout = 0 // the per-download context does it
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errRedirect
		}
		if len(via) >= 5 {
			return errors.New("Too many redirects.")
		}
		return nil
	}
	return &c
}

func (e *Eduroam) get(ctx context.Context, raw string, limit int64) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, errScheme
	}
	d := e.Timeout
	if d == 0 {
		d = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, errScheme
	}
	resp, err := e.client().Do(req)
	if err != nil {
		return nil, netError(ctx, err, u.Host)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered with error %d.", Clean(u.Host), resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return nil, errTooBig
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, netError(ctx, err, u.Host)
	}
	if int64(len(b)) > limit {
		return nil, errTooBig
	}
	return b, nil
}

func netError(ctx context.Context, err error, host string) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return context.Canceled
	}
	var ne net.Error
	var dns *net.DNSError
	var op *net.OpError
	switch {
	case errors.Is(err, errRedirect):
		return errRedirect
	case errors.As(err, &dns):
		return errOffline
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return fmt.Errorf("No answer from %s in time.", Clean(host))
	case errors.As(err, &op) && op.Op == "dial":
		return errOffline
	}
	return fmt.Errorf("Cannot download from %s: %s", Clean(host), Clean(err.Error()))
}

// Directory downloads and parses the list of institutions.
func (e *Eduroam) Directory(ctx context.Context) ([]Institution, error) {
	b, err := e.get(ctx, e.DirURL, maxDirectory)
	if err != nil {
		return nil, err
	}
	return parseDirectory(b)
}

// Profile downloads and parses the eap-config of a profile.
func (e *Eduroam) Profile(ctx context.Context, p IdProfile) (EapConfig, error) {
	if err := p.usable(); err != nil {
		return EapConfig{}, err
	}
	b, err := e.get(ctx, p.EapURL, maxEapConfig)
	if err != nil {
		return EapConfig{}, err
	}
	return parseEapConfig(b)
}

// usable says why a profile cannot be fetched, or nil.
func (p IdProfile) usable() error {
	switch {
	case p.Type == "eap-config" || p.Type == "" && p.EapURL != "":
		if p.EapURL == "" {
			return errors.New("This profile has no settings file.")
		}
		return nil
	case p.Type == "webview":
		return fmt.Errorf("This profile is only a web page: %s", Clean(p.WebURL))
	}
	return errors.New("This profile needs a login in a browser, which is not supported here.")
}

// ---- directory ----

type nameLang struct {
	Display string `json:"display"`
	Lang    string `json:"lang"`
}

// namesOf reads a name given as a list of {display, lang}, one such object or
// a plain string.
func namesOf(raw json.RawMessage) []nameLang {
	var l []nameLang
	if json.Unmarshal(raw, &l) == nil {
		return l
	}
	var o nameLang
	if json.Unmarshal(raw, &o) == nil && o.Display != "" {
		return []nameLang{o}
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return []nameLang{{Display: s}}
	}
	return nil
}

func textOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return Clean(s)
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}

func parseDirectory(b []byte) ([]Institution, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		return nil, errors.New("The list of institutions could not be read.")
	}
	type provider struct {
		ID       json.RawMessage `json:"id"`
		Country  string          `json:"country"`
		Name     json.RawMessage `json:"name"`
		Profiles []struct {
			ID   json.RawMessage `json:"id"`
			Name json.RawMessage `json:"name"`
			Type string          `json:"type"`
			Eap  string          `json:"eapconfig_endpoint"`
			Web  string          `json:"webview_endpoint"`
		} `json:"profiles"`
	}
	var doc struct {
		Providers []provider `json:"providers"`
	}
	found := false
	if raw, ok := top[dirKey]; ok {
		found = json.Unmarshal(raw, &doc) == nil
	} else { // the key may change with a new version: take any with providers
		for _, raw := range top {
			if json.Unmarshal(raw, &doc) == nil && doc.Providers != nil {
				found = true
				break
			}
		}
	}
	if !found {
		return nil, errors.New("The list of institutions has an unknown format.")
	}
	var out []Institution
	for _, p := range doc.Providers {
		in := Institution{ID: textOf(p.ID), Country: strings.ToUpper(Clean(p.Country))}
		for _, n := range namesOf(p.Name) {
			if d := Clean(n.Display); d != "" {
				in.Names = append(in.Names, d)
				if in.Name == "" || strings.EqualFold(n.Lang, "en") {
					in.Name = d
				}
			}
		}
		if in.Name == "" {
			continue
		}
		for _, q := range p.Profiles {
			ip := IdProfile{ID: textOf(q.ID), Type: Clean(q.Type), EapURL: strings.TrimSpace(q.Eap), WebURL: strings.TrimSpace(q.Web)}
			if ns := namesOf(q.Name); len(ns) > 0 {
				ip.Name = Clean(ns[0].Display)
				for _, n := range ns {
					if strings.EqualFold(n.Lang, "en") {
						ip.Name = Clean(n.Display)
					}
				}
			}
			in.Profiles = append(in.Profiles, ip)
		}
		in.hay = Fold(strings.Join(in.Names, "\n"))
		out = append(out, in)
	}
	sort.SliceStable(out, func(i, j int) bool { return Fold(out[i].Name) < Fold(out[j].Name) })
	return out, nil
}

// Search returns the indexes of the institutions whose names (in any language)
// contain every word of the query, ignoring case and accents.
func Search(list []Institution, query string) []int {
	words := strings.Fields(Fold(query))
	var out []int
	for i, in := range list {
		ok := true
		for _, w := range words {
			if !strings.Contains(in.hay, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, i)
		}
	}
	return out
}

var accents = func() *strings.Replacer {
	var p []string
	for _, g := range []struct{ to, from string }{
		{"a", "àáâãäåāăą"}, {"c", "çćĉčċ"}, {"d", "ďđð"}, {"e", "èéêëēĕėęě"}, {"g", "ğĝġ"},
		{"i", "ìíîïĩīĭįı"}, {"l", "ĺľłļ"}, {"n", "ñńňņ"}, {"o", "òóôõöøōŏő"}, {"r", "ŕřŗ"},
		{"s", "śŝşšș"}, {"t", "ţťŧț"}, {"u", "ùúûüũūŭůűų"}, {"y", "ýÿ"}, {"z", "źżž"},
	} {
		for _, r := range g.from {
			p = append(p, string(r), g.to)
		}
	}
	p = append(p, "ß", "ss", "æ", "ae", "œ", "oe", "þ", "th")
	return strings.NewReplacer(p...)
}()

// Fold lowercases s and removes accents (č to c, š to s, ž to z, ...).
func Fold(s string) string {
	s = accents.Replace(strings.ToLower(s))
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) { // accents written as separate marks
			return -1
		}
		return r
	}, s)
}

// Clean makes downloaded text safe to print: control, escape and invisible
// formatting characters (also the ones that reorder text) are removed.
func Clean(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case r == unicode.ReplacementChar, unicode.IsControl(r), unicode.Is(unicode.Cf, r),
			unicode.Is(unicode.Zl, r), unicode.Is(unicode.Zp, r), !unicode.IsPrint(r) && r != ' ':
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		s = string(r[:119]) + "…"
	}
	return s
}

// ---- eap-config ----

type eapCA struct {
	Format string `xml:"format,attr"`
	Enc    string `xml:"encoding,attr"`
	Text   string `xml:",chardata"`
}

type eapAuth struct {
	Type      string   `xml:"EAPMethod>Type"`
	CAs       []eapCA  `xml:"ServerSideCredential>CA"`
	ServerIDs []string `xml:"ServerSideCredential>ServerID"`
	Outer     string   `xml:"ClientSideCredential>OuterIdentity"`
	Prefix    string   `xml:"ClientSideCredential>InnerIdentityPrefix"`
	Suffix    string   `xml:"ClientSideCredential>InnerIdentitySuffix"`
	InnerEAP  string   `xml:"InnerAuthenticationMethod>EAPMethod>Type"`
	InnerNon  string   `xml:"InnerAuthenticationMethod>NonEAPAuthMethod>Type"`
}

type eapFile struct {
	Providers []struct {
		Methods []eapAuth `xml:"AuthenticationMethods>AuthenticationMethod"`
	} `xml:"EAPIdentityProvider"`
}

var eapNames = map[int]string{13: "EAP-TLS (a personal certificate)", 17: "LEAP", 21: "TTLS", 23: "AKA",
	25: "PEAP", 43: "FAST", 18: "SIM"}

// methodOf maps outer and inner type numbers to an index in entMethods, -1 if
// the form cannot do it.
func methodOf(outer, innerEAP, innerNon int) int {
	switch {
	case outer == 25 && (innerEAP == 26 || innerNon == 3):
		return 0
	case outer == 21 && innerNon == 1:
		return 1
	case outer == 21 && innerNon == 3:
		return 2
	}
	return -1
}

func num(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return -1
	}
	return n
}

func parseEapConfig(b []byte) (EapConfig, error) {
	var f eapFile
	if err := xml.Unmarshal(b, &f); err != nil {
		return EapConfig{}, errors.New("The settings file could not be read.")
	}
	var seen []string
	var auth *eapAuth
	for _, p := range f.Providers {
		for i := range p.Methods {
			m := &p.Methods[i]
			outer := num(m.Type)
			if methodOf(outer, num(m.InnerEAP), num(m.InnerNon)) >= 0 {
				if auth == nil {
					auth = m
				}
				continue
			}
			name := eapNames[outer]
			if name == "" {
				name = "method " + strings.TrimSpace(m.Type)
			}
			if outer == 25 || outer == 21 {
				name += " with this inner login"
			}
			if !slices.Contains(seen, name) {
				seen = append(seen, name)
			}
		}
	}
	if auth == nil {
		if len(seen) == 0 {
			return EapConfig{}, errors.New("The settings file has no login method.")
		}
		return EapConfig{}, fmt.Errorf("This profile uses %s, which the form cannot do. It supports PEAP and TTLS with a password.",
			strings.Join(seen, ", "))
	}

	c := EapConfig{Method: methodOf(num(auth.Type), num(auth.InnerEAP), num(auth.InnerNon)),
		Anonymous: Clean(auth.Outer)}
	var ids []string
	for _, s := range auth.ServerIDs {
		for _, d := range strings.Split(s, ";") {
			if d = Clean(d); d != "" && !strings.ContainsAny(d, " ") && !slices.Contains(ids, d) {
				ids = append(ids, d)
			}
		}
	}
	c.Domain = strings.Join(ids, ";") // NetworkManager takes a ;-separated list
	if suf := Clean(auth.Suffix); suf != "" {
		c.UserHint = Clean(auth.Prefix) + "user@" + suf
	}
	for _, ca := range auth.CAs {
		der, err := decodeCA(ca)
		if err != nil {
			return EapConfig{}, err
		}
		if !slices.ContainsFunc(c.CAs, func(x []byte) bool { return string(x) == string(der) }) {
			c.CAs = append(c.CAs, der)
		}
	}
	return c, nil
}

var errBadCert = errors.New("The profile has a certificate that is not valid, refused.")

func decodeCA(ca eapCA) ([]byte, error) {
	if (ca.Format != "" && !strings.EqualFold(ca.Format, "X.509")) ||
		(ca.Enc != "" && !strings.EqualFold(ca.Enc, "base64")) {
		return nil, errBadCert
	}
	txt := strings.TrimSpace(ca.Text)
	var der []byte
	if strings.HasPrefix(txt, "-----BEGIN") { // a PEM block instead of bare base64
		bl, _ := pem.Decode([]byte(txt))
		if bl == nil {
			return nil, errBadCert
		}
		der = bl.Bytes
	} else {
		txt = strings.Join(strings.Fields(txt), "")
		var err error
		if der, err = base64.StdEncoding.DecodeString(txt); err != nil {
			return nil, errBadCert
		}
	}
	if _, err := x509.ParseCertificate(der); err != nil {
		return nil, errBadCert
	}
	return der, nil
}

// ---- saving the CA ----

// slug makes a file name from a name.
func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range Fold(s) {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 60 {
		out = strings.Trim(out[:60], "-")
	}
	if out == "" {
		out = "eduroam"
	}
	return out
}

// saveCAs writes the certificates as one PEM file in dir and returns its path.
// A file with other content is never replaced: the next free name is used.
func saveCAs(dir, name string, ders [][]byte) (string, error) {
	var data []byte
	for _, d := range ders {
		if _, err := x509.ParseCertificate(d); err != nil {
			return "", errBadCert
		}
		data = append(data, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: d})...)
	}
	if len(data) == 0 {
		return "", errors.New("no certificate")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("Cannot save the certificate: %w", err)
	}
	base := slug(name)
	for i := 1; i < 100; i++ {
		fn := base + ".pem"
		if i > 1 {
			fn = fmt.Sprintf("%s-%d.pem", base, i)
		}
		p := filepath.Join(dir, fn)
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, err = f.Write(data)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				os.Remove(p)
				return "", fmt.Errorf("Cannot save the certificate: %w", err)
			}
			return p, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("Cannot save the certificate: %w", err)
		}
		if old, err := os.ReadFile(p); err == nil && string(old) == string(data) {
			return p, nil // the same file from an earlier time
		}
	}
	return "", errors.New("Cannot save the certificate: too many files with this name.")
}

// caDirer is implemented by backends that keep the certificates elsewhere (demo).
type caDirer interface{ CADir() string }

func defaultCADir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "eduroam"), nil
}

// tilde shortens a path in the home folder to ~/..., the way the form shows it.
func tilde(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home+"/") {
		return "~" + p[len(home):]
	}
	return p
}
