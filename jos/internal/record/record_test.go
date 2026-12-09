package record

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSaveLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "record")
	want := Options{What: "screen", Desktop: true, Mic: true, Webcam: "large", Countdown: true}
	if err := Save(p, want); err != nil {
		t.Fatal(err)
	}
	if got := Load(p); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got := Load(filepath.Join(t.TempDir(), "none")); got != Defaults() {
		t.Errorf("missing file: got %+v", got)
	}
}

func TestChange(t *testing.T) {
	m := New(Defaults(), "", true, time.Now())
	m.cur = rWebcam
	m.change(1)
	if m.o.Webcam != "off" {
		t.Error("webcam must stay off without a camera")
	}
	m = New(Defaults(), "cam", true, time.Now())
	m.cur = rWebcam
	m.change(-1)
	if m.o.Webcam != "large" {
		t.Errorf("got %q", m.o.Webcam)
	}
}
