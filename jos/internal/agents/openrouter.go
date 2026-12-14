package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/just-os/jos/internal/style"
)

// OpenRouter credit and spending. The key is a management key (the credits,
// keys and activity endpoints refuse ordinary API keys). It is sent only to
// openrouter.ai, in the Authorization header, and never shown anywhere.

const (
	orBase    = "https://openrouter.ai/api/v1"
	orEnvName = "OPENROUTER_MANAGEMENT_KEY"
	orTimeout = 10 * time.Second
	orMaxBody = 8 << 20
)

var (
	// ErrNoKey means no OpenRouter key is set anywhere.
	ErrNoKey = errors.New("no OpenRouter key")
	// ErrBadKey means OpenRouter refused the key.
	ErrBadKey = errors.New("OpenRouter refused the key: it is wrong or not a management key")
	errFormat = errors.New("the key has spaces or odd characters")
)

// Source says where the key in use comes from.
type Source int

const (
	SrcNone   Source = iota
	SrcEnv           // OPENROUTER_MANAGEMENT_KEY
	SrcFile          // ~/.config/just-os/openrouter_key
	SrcAPIEnv        // ~/.config/secrets/api.env
)

// Credit is what OpenRouter says about the account. A Has flag is false when
// that part could not be fetched; the UI then shows nothing for it.
type Credit struct {
	Bought, Used float64
	Left         float64

	HasToday bool
	Today    float64 // current UTC day, from the keys' usage_daily

	HasDays      bool
	Week, Month  float64 // 7 and 30 completed UTC days, ending yesterday
	Top          []ModelCost
	TopHasModels bool
}

// ModelCost is one model's spend over the last 7 completed UTC days.
type ModelCost struct {
	Name string
	Cost float64
}

// Router is everything the UI needs from OpenRouter.
type Router interface {
	// Source says where the key comes from, SrcNone if there is none.
	Source() Source
	// Fetch returns credit and spending; ErrNoKey when there is no key.
	Fetch() (Credit, error)
	// Balance returns only the credit left (one call).
	Balance() (float64, error)
	// Save checks the key with one call, then stores it in the just-os file.
	Save(key string) error
	// Remove deletes the just-os key file.
	Remove() error
}

// OR is the real OpenRouter client.
type OR struct {
	Base      string       // API base, https://openrouter.ai/api/v1
	HTTP      *http.Client // no redirects
	ConfigDir string       // ~/.config
	JosHome   string       // ~/.local/share/jos-home, never a place for the key
	Getenv    func(string) string
	Timeout   time.Duration
	Now       func() time.Time
}

// NewOR builds the client for this user.
func NewOR() *OR {
	home, _ := os.UserHomeDir()
	cfg, err := os.UserConfigDir()
	if err != nil {
		cfg = filepath.Join(home, ".config")
	}
	return &OR{
		Base:      orBase,
		HTTP:      newHTTP(),
		ConfigDir: cfg,
		JosHome:   filepath.Join(home, ".local", "share", "jos-home"),
		Getenv:    os.Getenv,
		Timeout:   orTimeout,
		Now:       time.Now,
	}
}

// newHTTP returns a client that never follows a redirect, so the key cannot
// be sent to another host.
func newHTTP() *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// KeyFile is the file `o` manages.
func (c *OR) KeyFile() string { return filepath.Join(c.ConfigDir, "just-os", "openrouter_key") }

// APIEnvFile is the shared secrets file the key may also come from.
func (c *OR) APIEnvFile() string { return filepath.Join(c.ConfigDir, "secrets", "api.env") }

// key returns the key in use and where it is from. Order: environment, the
// just-os file, api.env.
func (c *OR) key() (string, Source) {
	if k := strings.TrimSpace(c.Getenv(orEnvName)); k != "" {
		return k, SrcEnv
	}
	if b, err := readSmall(c.KeyFile()); err == nil {
		if k := strings.TrimSpace(string(b)); k != "" {
			return k, SrcFile
		}
	}
	if f, err := os.Open(c.APIEnvFile()); err == nil {
		defer f.Close()
		if k := ParseAPIEnv(io.LimitReader(f, 1<<20), orEnvName); k != "" {
			return k, SrcAPIEnv
		}
	}
	return "", SrcNone
}

func (c *OR) Source() Source { _, s := c.key(); return s }

func readSmall(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 64<<10))
}

// ParseAPIEnv finds NAME=value in a shell-style env file. It accepts a leading
// `export`, single or double quotes and a trailing " # comment". It never
// runs or expands anything. The last assignment wins, as in a shell.
func ParseAPIEnv(r io.Reader, name string) string {
	var val string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if rest, ok := strings.CutPrefix(l, "export"); ok && rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
			l = strings.TrimSpace(rest)
		}
		k, v, ok := strings.Cut(l, "=")
		if !ok || strings.TrimSpace(k) != name {
			continue
		}
		v = strings.TrimSpace(v)
		if v != "" && (v[0] == '"' || v[0] == '\'') {
			if end := strings.IndexByte(v[1:], v[0]); end >= 0 {
				val = v[1 : 1+end]
			} else {
				val = ""
			}
		} else {
			if i := strings.Index(v, " #"); i >= 0 {
				v = v[:i]
			}
			if i := strings.Index(v, "\t#"); i >= 0 {
				v = v[:i]
			}
			val = strings.TrimSpace(v)
		}
	}
	return val
}

// validKey allows printable ASCII only (also keeps the header safe).
func validKey(k string) bool {
	if k == "" || len(k) > 512 {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] <= 0x20 || k[i] >= 0x7f {
			return false
		}
	}
	return true
}

// ---- HTTP ----

type httpErr struct{ code int }

func (e httpErr) Error() string { return fmt.Sprintf("HTTP %d", e.code) }

// get fetches one endpoint and decodes the JSON reply into out.
func (c *OR) get(ctx context.Context, key, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+path, nil)
	if err != nil {
		return errors.New("bad request")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return netErr(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return ErrBadKey
	}
	if resp.StatusCode != 200 {
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return errors.New("unexpected redirect, not followed")
		}
		return httpErr{resp.StatusCode}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, orMaxBody)).Decode(out); err != nil {
		return errors.New("unexpected reply")
	}
	return nil
}

// netErr turns a transport error into a short text without the URL.
func netErr(ctx context.Context, err error) error {
	var ne net.Error
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return errors.New("timed out")
	case errors.Is(ctx.Err(), context.Canceled):
		return errors.New("cancelled")
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return errors.New("cannot reach openrouter.ai")
	}
	return errors.New("network error")
}

// Describe gives the short text the UI shows for an error.
func describeOR(err error) string {
	var he httpErr
	switch {
	case errors.Is(err, ErrBadKey), errors.Is(err, errFormat):
		return err.Error()
	case errors.As(err, &he) && he.code == 429:
		return "rate limited (HTTP 429)"
	case errors.As(err, &he) && he.code >= 500:
		return fmt.Sprintf("OpenRouter is down (%s)", he)
	}
	return err.Error()
}

type creditsReply struct {
	Data struct {
		TotalCredits float64 `json:"total_credits"`
		TotalUsage   float64 `json:"total_usage"`
	} `json:"data"`
}

func (c *OR) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), c.Timeout)
}

func (c *OR) Balance() (float64, error) {
	k, _ := c.key()
	if k == "" {
		return 0, ErrNoKey
	}
	if !validKey(k) {
		return 0, errFormat
	}
	ctx, cancel := c.ctx()
	defer cancel()
	var r creditsReply
	if err := c.get(ctx, k, "/credits", &r); err != nil {
		return 0, err
	}
	return r.Data.TotalCredits - r.Data.TotalUsage, nil
}

type keysReply struct {
	Data []struct {
		UsageDaily float64 `json:"usage_daily"`
	} `json:"data"`
}

type activityReply struct {
	Data []struct {
		Date  string  `json:"date"`
		Model string  `json:"model"`
		Usage float64 `json:"usage"`
	} `json:"data"`
}

// Fetch asks for credits, keys and activity at the same time. Only the credits
// call is needed: if keys or activity fail, that part is left out.
func (c *OR) Fetch() (Credit, error) {
	k, _ := c.key()
	if k == "" {
		return Credit{}, ErrNoKey
	}
	if !validKey(k) {
		return Credit{}, errFormat
	}
	ctx, cancel := c.ctx()
	defer cancel()

	var (
		wg                     sync.WaitGroup
		cr                     creditsReply
		crErr, keysErr, actErr error
		today                  float64
		act                    activityReply
	)
	wg.Add(3)
	go func() { defer wg.Done(); crErr = c.get(ctx, k, "/credits", &cr) }()
	go func() { defer wg.Done(); today, keysErr = c.todaySpend(ctx, k) }()
	go func() { defer wg.Done(); actErr = c.get(ctx, k, "/activity", &act) }()
	wg.Wait()
	if crErr != nil {
		return Credit{}, crErr
	}
	out := Credit{
		Bought: cr.Data.TotalCredits,
		Used:   cr.Data.TotalUsage,
		Left:   cr.Data.TotalCredits - cr.Data.TotalUsage,
	}
	if keysErr == nil {
		out.HasToday, out.Today = true, today
	}
	if actErr == nil {
		out.fromActivity(act, c.Now().UTC())
	}
	return out, nil
}

// todaySpend sums usage_daily (the current UTC day) over all keys.
func (c *OR) todaySpend(ctx context.Context, key string) (float64, error) {
	var sum float64
	n := 0
	for page := 0; page < 20; page++ {
		var r keysReply
		if err := c.get(ctx, key, fmt.Sprintf("/keys?include_disabled=true&offset=%d", n), &r); err != nil {
			return 0, err
		}
		if len(r.Data) == 0 {
			break
		}
		for _, d := range r.Data {
			sum += d.UsageDaily
		}
		n += len(r.Data)
	}
	return sum, nil
}

// fromActivity adds the 7 and 30 day sums and the top models. The activity
// call returns only completed UTC days, so both windows end yesterday.
func (cr *Credit) fromActivity(a activityReply, now time.Time) {
	day := func(d time.Time) string { return d.Format("2006-01-02") }
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	from7, from30 := day(today.AddDate(0, 0, -7)), day(today.AddDate(0, 0, -30))
	end := day(today) // exclusive
	per := map[string]float64{}
	for _, r := range a.Data {
		if len(r.Date) < 10 {
			continue
		}
		d := r.Date[:10]
		if d >= end || d < from30 {
			continue
		}
		cr.Month += r.Usage
		if d >= from7 {
			cr.Week += r.Usage
			per[r.Model] += r.Usage
		}
	}
	cr.HasDays = true
	for m, v := range per {
		if v > 0 {
			cr.Top = append(cr.Top, ModelCost{m, v})
		}
	}
	sort.Slice(cr.Top, func(i, j int) bool {
		if cr.Top[i].Cost != cr.Top[j].Cost {
			return cr.Top[i].Cost > cr.Top[j].Cost
		}
		return cr.Top[i].Name < cr.Top[j].Name
	})
	if len(cr.Top) > 3 {
		cr.Top = cr.Top[:3]
	}
	cr.TopHasModels = len(cr.Top) > 0
}

// ---- key file ----

func under(p, root string) bool {
	if root == "" {
		return false
	}
	r, err := filepath.EvalSymlinks(root)
	if err != nil {
		r = root
	}
	rel, err := filepath.Rel(r, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Save checks the key with one call, then writes it atomically.
func (c *OR) Save(key string) error {
	key = strings.TrimSpace(key)
	if !validKey(key) {
		return errFormat
	}
	ctx, cancel := c.ctx()
	defer cancel()
	var r creditsReply
	if err := c.get(ctx, key, "/credits", &r); err != nil {
		return err
	}
	dir := filepath.Dir(c.KeyFile())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errors.New("cannot create the key folder")
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || under(real, c.JosHome) {
		return errors.New("refusing to store the key inside jos-home")
	}
	if p, err := filepath.EvalSymlinks(c.KeyFile()); err == nil && under(p, c.JosHome) {
		return errors.New("refusing to store the key inside jos-home")
	}
	_ = os.Chmod(real, 0o700)
	tmp, err := os.CreateTemp(real, ".openrouter_key-*")
	if err != nil {
		return errors.New("cannot write the key file")
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(name)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return errors.New("cannot write the key file")
	}
	if _, err := tmp.WriteString(key + "\n"); err != nil {
		tmp.Close()
		return errors.New("cannot write the key file")
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return errors.New("cannot write the key file")
	}
	if err := tmp.Close(); err != nil {
		return errors.New("cannot write the key file")
	}
	if err := os.Rename(name, filepath.Join(real, filepath.Base(c.KeyFile()))); err != nil {
		return errors.New("cannot write the key file")
	}
	ok = true
	return nil
}

func (c *OR) Remove() error {
	if err := os.Remove(c.KeyFile()); err != nil && !os.IsNotExist(err) {
		return errors.New("cannot remove the key file")
	}
	return nil
}

// ---- text helpers ----

// cleanText drops control and invisible format characters (a model name comes
// from the network) and cuts the result to w cells.
func cleanText(s string, w int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
	return ansi.Truncate(strings.TrimSpace(s), max(w, 1), style.Ellipsis)
}

func money(v float64) string {
	switch {
	case v < 0:
		return "-" + money(-v)
	case v > 0 && v < 0.005:
		return "<$0.01"
	}
	return fmt.Sprintf("$%.2f", v)
}
