package update

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

func TestParsePending(t *testing.T) {
	out := "foo 1.0-1 -> 1.1-1\nbar 2 -> 3 [ignored]\n\njunk\nbaz 0.1 -> 0.2\n"
	got := parsePending(out)
	want := []pending{{"foo", "1.0-1", "1.1-1"}, {"baz", "0.1", "0.2"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if len(parsePending("")) != 0 {
		t.Fatal("empty output must give nothing")
	}
}

func TestHoldReasons(t *testing.T) {
	old := now.Add(-10 * 24 * time.Hour).Unix()
	info := map[string]aurInfo{
		"fresh":     {Name: "fresh", Maintainer: "a", LastModified: now.Add(-5 * time.Hour).Unix()},
		"edge":      {Name: "edge", Maintainer: "a", LastModified: now.Add(-minAge).Unix()},
		"justunder": {Name: "justunder", Maintainer: "a", LastModified: now.Add(-minAge + time.Second).Unix()},
		"day":       {Name: "day", Maintainer: "a", LastModified: now.Add(-30 * time.Hour).Unix()},
		"changed":   {Name: "changed", Maintainer: "b", LastModified: old},
		"orphaned":  {Name: "orphaned", Maintainer: "", LastModified: old},
		"adopted":   {Name: "adopted", Maintainer: "c", LastModified: old},
		"same":      {Name: "same", Maintainer: "a", LastModified: old},
		"new":       {Name: "new", Maintainer: "z", LastModified: old},
		"both":      {Name: "both", Maintainer: "b", LastModified: now.Add(-time.Hour).Unix()},
	}
	stored := map[string]string{"changed": "a", "orphaned": "a", "adopted": "", "same": "a", "both": "a", "fresh": "a"}
	tests := []struct {
		name string
		want []string
	}{
		{"fresh", []string{"changed 5 hours ago"}},
		{"edge", nil},
		{"justunder", []string{"changed 2 days ago"}},
		{"day", []string{"changed 1 day ago"}},
		{"changed", []string{"maintainer changed: a → b"}},
		{"orphaned", []string{"maintainer changed: a → none"}},
		{"adopted", []string{"maintainer changed: none → c"}},
		{"same", nil},
		{"new", nil},
		{"gone", []string{"no longer in the AUR"}},
		{"both", []string{"changed 1 hour ago", "maintainer changed: a → b"}},
	}
	for _, tc := range tests {
		got := holdReasons(tc.name, info, stored, now)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestStateMerge(t *testing.T) {
	info := map[string]aurInfo{"a": {Maintainer: "new"}, "b": {Maintainer: ""}, "c": {Maintainer: "x"}}
	stored := map[string]string{"a": "old"}
	got, changed := withBaseline(stored, info)
	if !changed || got["a"] != "old" || got["b"] != "" || got["c"] != "x" {
		t.Fatalf("baseline: %v", got)
	}
	if _, ok := got["b"]; !ok {
		t.Fatal("orphaned must be recorded")
	}
	if stored["c"] != "" || len(stored) != 1 {
		t.Fatal("input modified")
	}
	if _, changed := withBaseline(got, info); changed {
		t.Fatal("second baseline must not change")
	}
	// Only approved packages get the new maintainer.
	ap := withApproved(got, info, []string{"a"})
	if ap["a"] != "new" || ap["c"] != "x" || got["a"] != "old" {
		t.Fatalf("approved: %v", ap)
	}
}

func TestYayArgs(t *testing.T) {
	if got := yayArgs(nil); !reflect.DeepEqual(got, []string{"-Sua"}) {
		t.Fatal(got)
	}
	if got := yayArgs([]string{"a", "b"}); !reflect.DeepEqual(got, []string{"-Sua", "--ignore", "a,b"}) {
		t.Fatal(got)
	}
}

func TestFetchInfo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		args := r.URL.Query()["arg[]"]
		if !reflect.DeepEqual(args, []string{"foo", "bar+baz"}) {
			t.Errorf("args %v", args)
		}
		w.Write([]byte(`{"resultcount":2,"results":[
			{"Name":"foo","Version":"1-1","Maintainer":"me","LastModified":1700000000},
			{"Name":"bar+baz","Version":"2-1","Maintainer":null,"LastModified":1700000001}],"type":"multiinfo","version":5}`))
	}))
	defer srv.Close()
	m, err := fetchInfo(srv.URL, []string{"foo", "bar+baz"})
	if err != nil {
		t.Fatal(err)
	}
	if m["foo"].Maintainer != "me" || m["foo"].LastModified != 1700000000 || m["bar+baz"].Maintainer != "" || len(m) != 2 {
		t.Fatalf("got %v", m)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer bad.Close()
	if _, err := fetchInfo(bad.URL, []string{"foo"}); err == nil {
		t.Fatal("want error on HTTP 500")
	}
}
