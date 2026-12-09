// Package drives is the `jos drives` TUI: removable (USB) drives, mount,
// unmount, eject.
package drives

// Part is one filesystem on a drive: a partition, or the whole drive when it
// has no partition table.
type Part struct {
	Path   string // /dev/sdb1
	Label  string
	FSType string
	Size   int64 // bytes
	Mount  string
}

// Mountable reports whether udisks can mount the filesystem directly.
func (p Part) Mountable() bool {
	switch p.FSType {
	case "", "crypto_LUKS", "swap", "LVM2_member", "linux_raid_member":
		return false
	}
	return true
}

// Drive is one removable disk with its filesystems.
type Drive struct {
	Path  string // /dev/sdb
	Model string
	Tran  string // usb, mmc, ...
	Size  int64
	Parts []Part
}

// Backend is everything the UI needs from the system.
type Backend interface {
	Drives() ([]Drive, error)
	Mount(dev string) (string, error) // returns the mount point
	Unmount(dev string) error
	PowerOff(disk string) error
}
