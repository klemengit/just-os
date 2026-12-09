package extrasmgr

import (
	"slices"
	"sync"

	tea "charm.land/bubbletea/v2"
)

// Demo is a fake backend: it reads nothing and writes nothing.
type Demo struct {
	mu sync.Mutex
	ex []Extra
}

func NewDemo() *Demo {
	return &Demo{ex: []Extra{
		{Name: "langs", Desc: "Programming languages: uv for Python and rust (cargo).", Status: On},
		{Name: "tailscale", Desc: "Tailscale: the package and its daemon (sign in once with `sudo tailscale up`). Gives `jos tailscale` and the shield icon in the bar.", Status: On},
		{Name: "vpn", Desc: "Work VPN (GlobalProtect): openconnect plus gpconnect for the SAML login.", Status: Off},
		{Name: "teamtools", Desc: "Tools of the shared team layer.", Status: Layer, Layer: "team"},
	}}
}

func (d *Demo) Extras() ([]Extra, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.ex), nil
}

func (d *Demo) PlanRemove(names []string) ([]Plan, error) {
	var out []Plan
	for _, n := range names {
		p := Plan{Name: n}
		switch n {
		case "tailscale":
			p.Scripts = []string{"10-tailscale.sh"}
			p.Remove = []string{"tailscale"}
		case "langs":
			p.Remove = []string{"rust"}
			p.Keep = []Keep{{"uv", "used by extra vpn"}}
			p.Fallback = true
		default:
			p.Remove = []string{"openconnect", "python-keyring"}
		}
		out = append(out, p)
	}
	return out, nil
}

func (d *Demo) ApplyCmd(add, remove []string) tea.Cmd {
	return func() tea.Msg {
		d.mu.Lock()
		defer d.mu.Unlock()
		for i := range d.ex {
			if slices.Contains(add, d.ex[i].Name) {
				d.ex[i].Status = On
			}
			if slices.Contains(remove, d.ex[i].Name) {
				d.ex[i].Status = Off
			}
		}
		return opMsg{text: "Done (demo)"}
	}
}
