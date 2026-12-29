// Package top is `jos top`: a small system monitor that says where the memory
// and the CPU go, in programs that can be closed.
package top

// Mem is the RAM breakdown, all in bytes.
type Mem struct {
	Total    uint64
	Used     uint64 // MemTotal - MemAvailable, as free counts it; 0 if unknown
	Programs uint64 // AnonPages
	RAMFiles uint64 // Shmem: files in RAM folders and memory shared by programs
	Zswap    uint64 // compressed swap held in RAM (zswap pool and zram)
	Kernel   uint64 // Slab + KernelStack + PageTables
	Cache    uint64 // disk cache, given back when needed
	Other    uint64 // what the rows above do not cover (drivers, GPU)
	Free     uint64

	SwapTotal, SwapUsed uint64
	Tmp                 uint64 // used size of /tmp, partly in swap possibly
}

// CPU is the processor reading. Pct is -1 until two samples exist.
type CPU struct {
	Pct                  float64
	Load1, Load5, Load15 float64
}

// Temp is one temperature sensor, in deg C.
type Temp struct {
	Name string // "CPU", "SSD", "Wi-Fi", "board" or "NVIDIA"
	C    float64
}

// Intel is the integrated GPU clock; the current clock is the "busy" proxy.
type Intel struct{ Act, Max int } // MHz

// Nvidia is the discrete GPU. Asleep cards are never queried.
type Nvidia struct {
	Asleep            bool
	Known             bool // the numbers below were read
	Util              int  // %
	MemUsed, MemTotal int  // MiB
	Temp              int  // deg C
}

// Program is one thing that can be closed.
type Program struct {
	Kind    string // "terminal", "service" or "app"
	ID      string // hc address, systemd unit or PID
	Name    string // what close checks and shows
	Bytes   uint64 // own memory plus swap
	CPU     float64
	Windows int
	Title   string // title of its window, when it has just one
}

// Key identifies a program across refreshes.
func (p Program) Key() string { return p.Kind + "\t" + p.ID }

// State is one snapshot. A nil GPU is not there.
type State struct {
	CPU      CPU
	Mem      Mem
	Temps    []Temp
	Intel    *Intel
	Nvidia   *Nvidia
	Programs []Program // biggest memory first
}

// Backend reads the system and acts on it.
type Backend interface {
	Snapshot() (State, error)
	// Close asks a program to end, never by force.
	Close(Program) error
	// Ask starts an agent with the prompt and returns its hc address.
	Ask(prompt string) (string, error)
}
