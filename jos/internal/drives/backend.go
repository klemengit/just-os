// Package drives is the `jos drives` TUI: removable (USB) drives, mount,
// unmount, eject.
package drives

import "errors"

// ErrPassphrase means the passphrase of an encrypted drive was wrong.
var ErrPassphrase = errors.New("wrong passphrase")

// Part is one filesystem on a drive: a partition, or the whole drive when it
// has no partition table.
type Part struct {
	Path   string // /dev/sdb1
	Label  string
	FSType string
	Size   int64 // bytes
	Mount  string
	Parent string // for the opened (decrypted) side of an encrypted partition: its /dev path
}

// Encrypted reports whether the filesystem is a LUKS container (locked, or
// unlocked with its opened side listed as the next Part).
func (p Part) Encrypted() bool { return p.FSType == "crypto_LUKS" }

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
	// Unlock opens the encrypted partition dev and returns the path of its
	// opened side. A wrong passphrase gives ErrPassphrase. The backend must
	// not keep pass, nor put it in an argument, a log or a file.
	Unlock(dev string, pass []byte) (string, error)
	Lock(dev string) error
	Unmount(dev string) error
	PowerOff(disk string) error
}
