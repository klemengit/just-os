package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const feed = `<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0"><channel><title>Arch Linux: Recent news updates</title>
<item><title>Older post</title><link>https://archlinux.org/news/older/</link><pubDate>Mon, 03 Nov 2025 10:00:00 +0000</pubDate></item>
<item><title>Manual step needed</title><link>https://archlinux.org/news/manual/</link><pubDate>Sat, 06 Dec 2025 18:30:00 +0000</pubDate></item>
<item><title>Bad date</title><link>x</link><pubDate>yesterday</pubDate></item>
</channel></rss>`

func TestFeedSince(t *testing.T) {
	items, err := parseFeed(strings.NewReader(feed))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Title != "Manual step needed" {
		t.Fatalf("want 2 items newest first, got %+v", items)
	}
	seen := time.Date(2025, 11, 20, 0, 0, 0, 0, time.UTC)
	fresh := since(items, seen)
	if len(fresh) != 1 || fresh[0].Link != "https://archlinux.org/news/manual/" {
		t.Errorf("since: got %+v", fresh)
	}
	if len(since(items, items[0].Date)) != 0 {
		t.Error("the item at the seen date must not show again")
	}
}

func TestKeepSudo(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte("#!/bin/sh\necho \"$*\" >> "+log+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	old := sudoEvery
	sudoEvery = 20 * time.Millisecond
	defer func() { sudoEvery = old }()
	stop := keepSudo()
	time.Sleep(150 * time.Millisecond)
	stop()
	b, _ := os.ReadFile(log)
	n := strings.Count(string(b), "-n -v")
	if n < 2 {
		t.Fatalf("keep-alive ran %d times", n)
	}
	time.Sleep(60 * time.Millisecond)
	if b2, _ := os.ReadFile(log); len(b2) != len(b) {
		t.Error("keep-alive kept running after stop")
	}
}
