package display

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Raise focuses this program's own window (the jos-popup terminal) again.
// A monitor change can move focus elsewhere, or leave the window on a
// workspace no monitor shows (its monitor went off or started mirroring);
// then the window moves to the focused monitor first.
func (h *Hypr) Raise() error {
	cj, err := exec.Command("hyprctl", "-j", "clients").Output()
	if err != nil {
		return err
	}
	mj, err := exec.Command("hyprctl", "-j", "monitors").Output()
	if err != nil {
		return err
	}
	var cs []hyprClient
	var ms []hyprOut
	if err := json.Unmarshal(cj, &cs); err != nil {
		return err
	}
	if err := json.Unmarshal(mj, &ms); err != nil {
		return err
	}
	for _, d := range raiseSteps(cs, ms, ancestors(os.Getpid())) {
		if out, err := exec.Command("hyprctl", "dispatch", d).CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v %s", d, err, out)
		}
	}
	return nil
}

type hyprClient struct {
	Address   string `json:"address"`
	Pid       int    `json:"pid"`
	At        [2]int `json:"at"`
	Size      [2]int `json:"size"`
	Floating  bool   `json:"floating"`
	Workspace struct {
		ID int `json:"id"`
	} `json:"workspace"`
}

type hyprOut struct {
	X, Y            int
	Width, Height   int
	Scale           float64
	Transform       int
	Focused         bool
	Disabled        bool
	MirrorOf        string `json:"mirrorOf"`
	ActiveWorkspace struct {
		ID int `json:"id"`
	} `json:"activeWorkspace"`
	SpecialWorkspace struct {
		ID int `json:"id"`
	} `json:"specialWorkspace"`
}

// raiseSteps returns the dispatches that bring the window of one of pids
// (nearest first) into view and focus it; none if there is no such window.
func raiseSteps(cs []hyprClient, ms []hyprOut, pids []int) []string {
	var c *hyprClient
	for _, p := range pids {
		for i := range cs {
			if cs[i].Pid == p {
				c = &cs[i]
				break
			}
		}
		if c != nil {
			break
		}
	}
	if c == nil {
		return nil
	}
	sel := luaQuote("address:" + c.Address)
	var steps []string
	shown, inside, focusedWS := false, false, 0
	cx, cy := c.At[0]+c.Size[0]/2, c.At[1]+c.Size[1]/2
	for _, m := range ms {
		if m.Disabled || (m.MirrorOf != "" && m.MirrorOf != "none") {
			continue
		}
		if m.ActiveWorkspace.ID == c.Workspace.ID || (m.SpecialWorkspace.ID != 0 && m.SpecialWorkspace.ID == c.Workspace.ID) {
			shown = true
		}
		w, h := m.Width, m.Height
		if m.Transform%2 == 1 {
			w, h = h, w
		}
		if m.Scale > 0 {
			w, h = int(float64(w)/m.Scale), int(float64(h)/m.Scale)
		}
		if cx >= m.X && cx < m.X+w && cy >= m.Y && cy < m.Y+h {
			inside = true
		}
		if m.Focused {
			focusedWS = m.ActiveWorkspace.ID
		}
	}
	if !shown && focusedWS != 0 {
		steps = append(steps, fmt.Sprintf("hl.dsp.window.move({ workspace = %s, window = %s, follow = false })",
			luaQuote(strconv.Itoa(focusedWS)), sel))
		inside = false
	}
	if c.Floating && !inside {
		steps = append(steps, fmt.Sprintf("hl.dsp.window.center({ window = %s })", sel))
	}
	return append(steps, fmt.Sprintf("hl.dsp.focus({ window = %s })", sel))
}

// ancestors is pid and its parents, nearest first.
func ancestors(pid int) []int {
	var out []int
	for i := 0; pid > 1 && i < 16; i++ {
		out = append(out, pid)
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			break
		}
		s := string(b)
		f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
		if len(f) < 2 {
			break
		}
		pid, _ = strconv.Atoi(f[1])
	}
	return out
}
