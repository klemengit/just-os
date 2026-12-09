package audio

import (
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

// Sys reads PipeWire with pw-dump and acts with wpctl.
type Sys struct{}

func NewSys() *Sys { return &Sys{} }

func (s *Sys) Snapshot() (State, error) {
	out, err := exec.Command("pw-dump").Output()
	if err != nil {
		return State{}, fmt.Errorf("pw-dump: %w", err)
	}
	return parseDump(out)
}

func (s *Sys) Step(id, delta int) error {
	sign := "+"
	if delta < 0 {
		sign, delta = "-", -delta
	}
	return wpctl("set-volume", strconv.Itoa(id), fmt.Sprintf("%d%%%s", delta, sign), "-l", "1.0")
}

func (s *Sys) ToggleMute(id int) error { return wpctl("set-mute", strconv.Itoa(id), "toggle") }
func (s *Sys) SetDefault(id int) error { return wpctl("set-default", strconv.Itoa(id)) }

func wpctl(args ...string) error {
	if out, err := exec.Command("wpctl", args...).CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("wpctl: %s", msg)
	}
	return nil
}

type dumpObj struct {
	ID    int            `json:"id"`
	Type  string         `json:"type"`
	Props map[string]any `json:"props"`
	Info  struct {
		Props  map[string]any               `json:"props"`
		Params map[string][]json.RawMessage `json:"params"`
	} `json:"info"`
	Metadata []struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	} `json:"metadata"`
}

func str(p map[string]any, k string) string {
	s, _ := p[k].(string)
	return s
}

func parseDump(b []byte) (State, error) {
	var objs []dumpObj
	if err := json.Unmarshal(b, &objs); err != nil {
		return State{}, fmt.Errorf("pw-dump: %w", err)
	}
	var defSink, defSource string
	var sinks, sources []Device
	var sinkNicks, sourceNicks []string
	var sinkDesc, sourceDesc []string
	for _, o := range objs {
		switch {
		case strings.HasSuffix(o.Type, "Metadata") && str(o.Props, "metadata.name") == "default":
			for _, e := range o.Metadata {
				var v struct {
					Name string `json:"name"`
				}
				_ = json.Unmarshal(e.Value, &v)
				switch e.Key {
				case "default.audio.sink":
					defSink = v.Name
				case "default.audio.source":
					defSource = v.Name
				}
			}
		case strings.HasSuffix(o.Type, "Node"):
			class := str(o.Info.Props, "media.class")
			if class != "Audio/Sink" && class != "Audio/Source" {
				continue
			}
			d := Device{ID: o.ID, Name: str(o.Info.Props, "node.name")}
			d.Percent, d.Muted = readProps(o.Info.Params["Props"])
			desc := str(o.Info.Props, "node.description")
			if desc == "" {
				desc = str(o.Info.Props, "device.description")
			}
			if desc == "" {
				desc = d.Name
			}
			nick := str(o.Info.Props, "node.nick")
			if str(o.Info.Props, "api.alsa.path") == "" && str(o.Info.Props, "alsa.card") == "" {
				nick = "" // only built-in ALSA devices have long chipset names
			}
			if class == "Audio/Sink" {
				sinks = append(sinks, d)
				sinkNicks, sinkDesc = append(sinkNicks, nick), append(sinkDesc, desc)
			} else {
				sources = append(sources, d)
				sourceNicks, sourceDesc = append(sourceNicks, nick), append(sourceDesc, desc)
			}
		}
	}
	label(sinks, sinkNicks, sinkDesc, defSink)
	label(sources, sourceNicks, sourceDesc, defSource)
	return State{Sinks: sinks, Sources: sources}, nil
}

// label picks the friendly name (short nick for built-in devices when it is
// unique, else the description), sorts by id and marks the default.
func label(l []Device, nicks, descs []string, def string) {
	count := map[string]int{}
	for _, n := range nicks {
		count[n]++
	}
	for i := range l {
		l[i].Label = descs[i]
		if nicks[i] != "" && count[nicks[i]] == 1 {
			l[i].Label = nicks[i]
		}
		l[i].Default = def != "" && l[i].Name == def
	}
	sort.SliceStable(l, func(a, b int) bool { return l[a].ID < l[b].ID })
}

// readProps returns volume (percent, as wpctl shows it: cube root of the
// linear channel average) and mute from the node's Props param.
func readProps(raw []json.RawMessage) (int, bool) {
	for _, r := range raw {
		var p struct {
			Volume   *float64  `json:"volume"`
			Mute     bool      `json:"mute"`
			Channels []float64 `json:"channelVolumes"`
		}
		if json.Unmarshal(r, &p) != nil || (p.Volume == nil && len(p.Channels) == 0) {
			continue
		}
		lin := 0.0
		if len(p.Channels) > 0 {
			for _, c := range p.Channels {
				lin += c
			}
			lin /= float64(len(p.Channels))
		} else {
			lin = *p.Volume
		}
		return int(math.Round(math.Cbrt(lin) * 100)), p.Mute
	}
	return 0, false
}
