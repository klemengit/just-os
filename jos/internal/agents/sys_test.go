package agents

import "testing"

func TestParseEmpty(t *testing.T) {
	st, err := Parse([]byte(`{"schemaVersion":1,"activeAccountNumber":null,"accounts":[]}`))
	if err != nil || len(st.Accounts) != 0 {
		t.Fatalf("got %v, %v", st, err)
	}
}

func TestLastLine(t *testing.T) {
	got := lastLine([]byte("\x1b[1mfirst\x1b[0m\n\x1b[32mAdded Account-1\x1b[0m\n\n"))
	if got != "Added Account-1" {
		t.Fatalf("got %q", got)
	}
}
