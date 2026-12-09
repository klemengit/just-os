package update

import (
	"encoding/xml"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const feedURL = "https://archlinux.org/feeds/news/"

// Item is one Arch news post.
type Item struct {
	Title string
	Link  string
	Date  time.Time
}

// parseFeed reads the RSS feed, newest first.
func parseFeed(r io.Reader) ([]Item, error) {
	var rss struct {
		Items []struct {
			Title   string `xml:"title"`
			Link    string `xml:"link"`
			PubDate string `xml:"pubDate"`
		} `xml:"channel>item"`
	}
	if err := xml.NewDecoder(r).Decode(&rss); err != nil {
		return nil, err
	}
	var items []Item
	for _, it := range rss.Items {
		d, err := time.Parse(time.RFC1123Z, strings.TrimSpace(it.PubDate))
		if err != nil {
			d, err = time.Parse(time.RFC1123, strings.TrimSpace(it.PubDate))
		}
		if err != nil {
			continue
		}
		items = append(items, Item{strings.TrimSpace(it.Title), strings.TrimSpace(it.Link), d})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Date.After(items[j].Date) })
	return items, nil
}

func fetchNews() ([]Item, error) {
	c := http.Client{Timeout: 10 * time.Second}
	resp, err := c.Get(feedURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &httpError{resp.Status}
	}
	return parseFeed(resp.Body)
}

type httpError struct{ status string }

func (e *httpError) Error() string { return "news feed: " + e.status }

// since returns the items newer than t, newest first.
func since(items []Item, t time.Time) []Item {
	var out []Item
	for _, it := range items {
		if it.Date.After(t) {
			out = append(out, it)
		}
	}
	return out
}

// seenFile keeps the date of the newest news item shown before the last update.
func seenFile() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "just-os", "news-seen")
}

// lastSeen returns the stored date; without one, news of the last 30 days counts as new.
func lastSeen(now time.Time) (time.Time, bool) {
	b, err := os.ReadFile(seenFile())
	if err == nil {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b))); err == nil {
			return t, true
		}
	}
	return now.AddDate(0, 0, -30), false
}

func saveSeen(t time.Time) error {
	f := seenFile()
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	return os.WriteFile(f, []byte(t.UTC().Format(time.RFC3339)+"\n"), 0o644)
}
