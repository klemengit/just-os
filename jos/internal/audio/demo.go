package audio

import (
	"errors"
	"sync"
)

// Demo is a fake backend: it reads nothing and writes nothing.
type Demo struct {
	mu sync.Mutex
	st State
}

func NewDemo() *Demo {
	return &Demo{st: State{
		Sinks: []Device{
			{ID: 59, Name: "spk", Label: "Speakers", Percent: 62, Default: true},
			{ID: 60, Name: "bt", Label: "WH-1000XM5", Percent: 40},
			{ID: 44, Name: "hdmi1", Label: "HDMI / DisplayPort 1", Percent: 100},
			{ID: 45, Name: "hdmi2", Label: "HDMI / DisplayPort 2", Percent: 100, Muted: true},
		},
		Sources: []Device{
			{ID: 71, Name: "dmic", Label: "Digital Microphone", Percent: 47, Default: true},
			{ID: 43, Name: "smic", Label: "Stereo Microphone", Percent: 100},
			{ID: 61, Name: "btmic", Label: "WH-1000XM5 Headset", Percent: 80, Muted: true},
		},
	}}
}

func (d *Demo) Snapshot() (State, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return State{Sinks: append([]Device(nil), d.st.Sinks...), Sources: append([]Device(nil), d.st.Sources...)}, nil
}

func (d *Demo) find(id int) (list []Device, i int, err error) {
	for _, l := range [][]Device{d.st.Sinks, d.st.Sources} {
		for i := range l {
			if l[i].ID == id {
				return l, i, nil
			}
		}
	}
	return nil, 0, errors.New("no such device")
}

func (d *Demo) Step(id, delta int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	l, i, err := d.find(id)
	if err != nil {
		return err
	}
	l[i].Percent = max(0, min(100, l[i].Percent+delta))
	return nil
}

func (d *Demo) ToggleMute(id int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	l, i, err := d.find(id)
	if err != nil {
		return err
	}
	l[i].Muted = !l[i].Muted
	return nil
}

func (d *Demo) SetDefault(id int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	l, i, err := d.find(id)
	if err != nil {
		return err
	}
	for j := range l {
		l[j].Default = j == i
	}
	return nil
}
