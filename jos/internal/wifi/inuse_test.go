package wifi

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func renderWith(t *testing.T, p *Primary, h int) string {
	t.Helper()
	d := NewDemo()
	st, _ := d.Snapshot()
	st.Primary = p
	return ansi.Strip(New(d, st, time.Now()).Render(72, h))
}

func TestInUseLine(t *testing.T) {
	d := NewDemo()
	st, _ := d.Snapshot()
	if out := ansi.Strip(New(d, st, time.Now()).Render(72, 22)); !strings.Contains(out, "In use: Ethernet  enp3s0  192.168.1.20") {
		t.Errorf("demo: no ethernet line:\n%s", out)
	}
	out := renderWith(t, &Primary{Kind: "wifi", Name: "eduroam", Iface: "wlp0s20f3", IP: "10.15.117.154"}, 22)
	if !strings.Contains(out, "In use: Wi-Fi  eduroam  10.15.117.154") {
		t.Errorf("no wifi line:\n%s", out)
	}
	if out := renderWith(t, nil, 22); !strings.Contains(out, "In use: Not connected") {
		t.Errorf("no disconnected line:\n%s", out)
	}
}

func TestInUseSmallHeight(t *testing.T) {
	for h := 6; h <= 12; h++ {
		out := renderWith(t, &Primary{Kind: "ethernet", Iface: "enp1s0", IP: "1.2.3.4"}, h)
		if n := strings.Count(out, "\n") + 1; n != h {
			t.Errorf("h=%d: rendered %d lines", h, n)
		}
	}
}
