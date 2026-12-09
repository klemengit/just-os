package drives

import (
	"errors"
	"sync"
)

// Demo is a fake backend: it reads nothing and writes nothing.
type Demo struct {
	mu sync.Mutex
	ds []Drive
}

func NewDemo() *Demo {
	return &Demo{ds: []Drive{
		{Path: "/dev/sdb", Model: "SanDisk Ultra", Tran: "usb", Size: 30_752_000_000, Parts: []Part{
			{Path: "/dev/sdb1", Label: "STICK", FSType: "vfat", Size: 30_750_000_000, Mount: "/run/media/me/STICK"},
		}},
		{Path: "/dev/sdc", Model: "WD Elements", Tran: "usb", Size: 1_000_204_886_016, Parts: []Part{
			{Path: "/dev/sdc1", Label: "Backup", FSType: "ext4", Size: 800_000_000_000},
			{Path: "/dev/sdc2", Label: "Photos", FSType: "exfat", Size: 200_000_000_000},
		}},
	}}
}

func (d *Demo) Drives() ([]Drive, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]Drive, len(d.ds))
	for i, dr := range d.ds {
		dr.Parts = append([]Part(nil), dr.Parts...)
		out[i] = dr
	}
	return out, nil
}

func (d *Demo) find(dev string) *Part {
	for i := range d.ds {
		for j := range d.ds[i].Parts {
			if d.ds[i].Parts[j].Path == dev {
				return &d.ds[i].Parts[j]
			}
		}
	}
	return nil
}

func (d *Demo) Mount(dev string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.find(dev)
	if p == nil {
		return "", errors.New("no such device")
	}
	p.Mount = "/run/media/me/" + p.Label
	return p.Mount, nil
}

func (d *Demo) Unmount(dev string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := d.find(dev); p != nil {
		p.Mount = ""
	}
	return nil
}

func (d *Demo) PowerOff(disk string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, dr := range d.ds {
		if dr.Path == disk {
			d.ds = append(d.ds[:i], d.ds[i+1:]...)
			return nil
		}
	}
	return errors.New("no such drive")
}
