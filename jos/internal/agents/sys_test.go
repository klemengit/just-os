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

// A plan without a 5h limit shows no 5h row; without any usage both rows stay.
func TestNoFiveHour(t *testing.T) {
	st, err := Parse([]byte(`{"accounts":[
		{"number":1,"usage":{"fiveHour":{"pct":34},"sevenDay":{"pct":62}}},
		{"number":2,"usage":{"sevenDay":{"pct":2}}},
		{"number":3,"usage":{}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false, true} {
		if got := st.Accounts[i].hasFiveHour(); got != want {
			t.Errorf("account %d: hasFiveHour = %v, want %v", i+1, got, want)
		}
	}
}
