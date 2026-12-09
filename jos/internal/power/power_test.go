package power

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStartFor(t *testing.T) {
	for _, c := range []struct{ end, cur, want int }{
		{80, 0, 0}, {80, 40, 40}, {80, 78, 75}, {80, 100, 75}, {60, 75, 55}, {3, 10, 0},
	} {
		if got := startFor(c.end, c.cur); got != c.want {
			t.Errorf("startFor(%d,%d)=%d want %d", c.end, c.cur, got, c.want)
		}
	}
}

func rd(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSetLimit(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "charge_control_start_threshold"), []byte("90"), 0o644)
	os.WriteFile(filepath.Join(d, "charge_control_end_threshold"), []byte("100"), 0o644)
	saved := filepath.Join(d, "saved")
	os.WriteFile(saved, nil, 0o664)
	if err := setLimit(d, saved, 80); err != nil {
		t.Fatal(err)
	}
	if rd(t, filepath.Join(d, "charge_control_end_threshold")) != "80" ||
		rd(t, filepath.Join(d, "charge_control_start_threshold")) != "75" || rd(t, saved) != "80\n" {
		t.Error("wrong values after setLimit 80")
	}
	if err := setLimit(d, saved, 100); err != nil {
		t.Fatal(err)
	}
	if rd(t, filepath.Join(d, "charge_control_start_threshold")) != "75" {
		t.Error("start should stay 75 when end is raised")
	}
	if setLimit(d, saved, 5) == nil {
		t.Error("5% should be refused")
	}
}

func TestSetLimitNoStart(t *testing.T) {
	d := t.TempDir() // Framework style: only the end file
	os.WriteFile(filepath.Join(d, "charge_control_end_threshold"), []byte("100"), 0o644)
	saved := filepath.Join(d, "saved")
	os.WriteFile(saved, nil, 0o664)
	if err := setLimit(d, saved, 60); err != nil || rd(t, filepath.Join(d, "charge_control_end_threshold")) != "60" {
		t.Fatal("end not set", err)
	}
}

func TestStepLimit(t *testing.T) {
	for _, c := range []struct{ cur, dir, want int }{
		{80, 0, 100}, {100, 0, 60}, {60, 0, 80}, {80, 1, 100}, {100, 1, 100}, {80, -1, 60}, {60, -1, 60}, {75, 1, 80}, {75, -1, 60},
	} {
		if got := stepLimit(c.cur, c.dir); got != c.want {
			t.Errorf("stepLimit(%d,%d)=%d want %d", c.cur, c.dir, got, c.want)
		}
	}
}
