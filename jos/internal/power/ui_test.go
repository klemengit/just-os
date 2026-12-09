package power

import (
	"testing"
	"time"
)

func TestLimitRowKeys(t *testing.T) {
	be := NewDemo()
	st, _ := be.Snapshot()
	m := New(be, st, time.Now())
	if m.cur != 2 || m.lead() != 1 {
		t.Fatalf("cursor should start on balanced (row 2), got %d", m.cur)
	}
	m.key("k")
	m.key("k")
	if !m.onLimit() {
		t.Fatal("not on limit row")
	}
	_, cmd := m.key("l")
	msg := cmd().(limitMsg)
	if msg.pct != 100 || msg.err != nil {
		t.Fatalf("l: %+v", msg)
	}
	m.Update(msg)
	if m.st.Bat.Limit != 100 {
		t.Error("limit not shown at once")
	}
}
