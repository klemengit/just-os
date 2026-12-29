package top

import (
	"strconv"
	"strings"
)

// parseMeminfo reads /proc/meminfo into the breakdown. zram is the RAM its
// compressed data takes (mem_used_total), 0 without zram.
func parseMeminfo(text string, zram uint64) Mem {
	kb := map[string]uint64{}
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		n, err := strconv.ParseUint(f[1], 10, 64)
		if err == nil {
			kb[strings.TrimSuffix(f[0], ":")] = n * 1024
		}
	}
	m := Mem{
		Total:     kb["MemTotal"],
		Programs:  kb["AnonPages"],
		RAMFiles:  kb["Shmem"],
		Zswap:     zram + kb["Zswap"],
		Kernel:    kb["Slab"] + kb["KernelStack"] + kb["PageTables"],
		Free:      kb["MemFree"],
		SwapTotal: kb["SwapTotal"],
		SwapUsed:  sub(kb["SwapTotal"], kb["SwapFree"]),
	}
	if avail, ok := kb["MemAvailable"]; ok {
		m.Used = sub(m.Total, avail)
	}
	// Cached includes Shmem; the reclaimable part of Slab is counted as kernel.
	m.Cache = sub(kb["Cached"]+kb["Buffers"], kb["Shmem"])
	m.Other = sub(m.Total, m.Programs+m.RAMFiles+m.Zswap+m.Kernel+m.Cache+m.Free)
	return m
}

func sub(a, b uint64) uint64 {
	if b > a {
		return 0
	}
	return a - b
}
