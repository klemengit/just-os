package display

import (
	"os"

	"golang.org/x/sys/unix"
)

// cellAspect is the terminal cell's height / width from its pixel size
// (foot reports it), or 0 when the terminal doesn't say.
func cellAspect() float64 {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Xpixel == 0 || ws.Ypixel == 0 || ws.Col == 0 || ws.Row == 0 {
		return 0
	}
	return (float64(ws.Ypixel) / float64(ws.Row)) / (float64(ws.Xpixel) / float64(ws.Col))
}

// aspect is the cell shape used to draw: measured, else 2.1 (typical
// monospace fonts with normal line spacing).
func (m *Model) aspect() float64 {
	if m.cellAR > 1 && m.cellAR < 4 {
		return m.cellAR
	}
	return 2.1
}
