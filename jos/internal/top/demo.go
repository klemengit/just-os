package top

import (
	"slices"
	"sync"
)

// Demo is a fake backend: it runs nothing and changes nothing.
type Demo struct {
	mu     sync.Mutex
	closed map[string]bool
}

func NewDemo() *Demo { return &Demo{closed: map[string]bool{}} }

func (d *Demo) Snapshot() (State, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	const gb, mb = 1 << 30, 1 << 20
	progs := []Program{
		{Kind: "app", ID: "1200", Name: "brave", Bytes: 3400 * mb, CPU: 9, Windows: 3},
		{Kind: "terminal", ID: "t4", Name: "claude in thesis", Bytes: 1900 * mb, CPU: 14},
		{Kind: "service", ID: "syncthing.service", Name: "syncthing", Bytes: 640 * mb, CPU: 1},
		{Kind: "app", ID: "1900", Name: "freecad", Bytes: 520 * mb, Windows: 1, Title: "bracket - FreeCAD"},
		{Kind: "terminal", ID: "t7", Name: "nvim in notes", Bytes: 140 * mb},
	}
	progs = slices.DeleteFunc(progs, func(p Program) bool { return d.closed[p.Key()] })
	return State{
		CPU:    CPU{Pct: 27, Load1: 1.4, Load5: 1.1, Load15: 0.9},
		Temps:  []Temp{{"CPU", 54}, {"SSD", 41}, {"Wi-Fi", 45}, {"board", 38}},
		Intel:  &Intel{Act: 450, Max: 1150},
		Nvidia: &Nvidia{Asleep: true},
		Mem: Mem{Total: 16 * gb, Used: 9450 * mb, Programs: 6600 * mb, RAMFiles: 900 * mb, Zswap: 700 * mb, Kernel: 950 * mb,
			Cache: 4200 * mb, Other: 300 * mb, Free: 2734 * mb, SwapTotal: 8 * gb, SwapUsed: 2300 * mb, Tmp: 1100 * mb},
		Programs: progs,
	}, nil
}

func (d *Demo) Close(p Program) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed[p.Key()] = true
	return nil
}

func (d *Demo) Ask(string) (string, error) { return "t99 (demo)", nil }
