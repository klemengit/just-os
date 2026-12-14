package wifi

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"
)

// Enterprise is an 802.1X login (eduroam, company networks).
type Enterprise struct {
	Identity  string
	Anonymous string // outer identity, sent unencrypted; empty = Identity
	Method    int    // index into entMethods
	CAFile    string // PEM or DER; empty = the system CAs when Domain is set
	Domain    string // the server certificate must be for this domain
}

var entMethods = []struct{ label, eap, phase2 string }{
	{"PEAP, MSCHAPv2", "peap", "mschapv2"},
	{"TTLS, PAP", "ttls", "pap"},
	{"TTLS, MSCHAPv2", "ttls", "mschapv2"},
}

// Verified reports whether the server has to prove who it is before it gets
// the password.
func (e Enterprise) Verified() bool { return e.CAFile != "" || e.Domain != "" }

// settings is the 802-1x section of the NetworkManager profile.
func (e Enterprise) settings(pw string) (map[string]dbus.Variant, error) {
	me := entMethods[e.Method]
	s := map[string]dbus.Variant{
		"eap":         dbus.MakeVariant([]string{me.eap}),
		"phase2-auth": dbus.MakeVariant(me.phase2),
		"identity":    dbus.MakeVariant(e.Identity),
		"password":    dbus.MakeVariant(pw),
	}
	if e.Anonymous != "" {
		s["anonymous-identity"] = dbus.MakeVariant(e.Anonymous)
	}
	if e.Domain != "" {
		s["domain-suffix-match"] = dbus.MakeVariant(e.Domain)
	}
	if e.CAFile != "" {
		p, err := caPath(e.CAFile)
		if err != nil {
			return nil, err
		}
		// NetworkManager wants a file:// path as NUL-terminated bytes
		s["ca-cert"] = dbus.MakeVariant([]byte("file://" + p + "\x00"))
	} else if e.Domain != "" {
		s["system-ca-certs"] = dbus.MakeVariant(true)
	}
	return s, nil
}

// caPath expands ~ and checks that the file holds a certificate, because
// NetworkManager only reports a broken one as a failed login.
func caPath(p string) (string, error) {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("CA file: use a full path (or ~/...)")
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("CA file: not found")
	}
	if err != nil {
		return "", fmt.Errorf("CA file: %w", err)
	}
	if bl, _ := pem.Decode(b); bl != nil {
		b = bl.Bytes
	}
	if _, err := x509.ParseCertificate(b); err != nil {
		return "", errors.New("CA file: not a certificate")
	}
	return p, nil
}
