package install

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/just-os/jos/internal/style"
)

// Steps. The first seven are counted in the top rule.
const (
	stNet = iota
	stDisk
	stNames
	stRegion
	stPass
	stHome
	stSummary
	stRun
	nCounted = 7
)

// Sub-screens of step 1.
const (
	dPick    = iota // which disk
	dMode           // erase it, one partition, or cfdisk
	dPart           // which partition
	dKind           // encrypted partition: erase it or reinstall
	dPass           // the current disk password (reinstall)
	dBoot           // keep the boot partition, or erase it
	dBootAsk        // type its name to erase it
)

type (
	cfdiskMsg struct{}
	disksMsg  struct {
		d   []Disk
		err error
	}
	luksMsg struct {
		users []string
		err   error
	}
	lineMsg string
	doneMsg int
	tickMsg time.Time
	pfMsg   Prefetch
)

// Model is the Bubble Tea model of the installer.
type Model struct {
	be   Backend
	dry  bool
	t0   time.Time
	w, h int

	dryEnv []string // set when --dry-run ends the wizard

	step, focus int
	tried       bool

	// network
	offline  bool // the ISO carries its packages: a network is optional
	np       int
	wifi     WifiState
	nCur     int
	npw      []rune
	nshow    bool
	scanning bool
	netErr   string
	netFor   string // the network being joined

	// step 1
	disks                  []Disk
	dsub                   int
	dCur, mCur, pCur, kCur int
	disk                   Disk
	part, esp              Part
	espInfo                ESPInfo
	espWhy, clearWhy       string // why it cannot be kept, why it cannot be erased; empty: can
	clearESP               bool   // erase (format) the boot partition
	pend                   string // "part" or "reinstall": where the boot screen leads
	bootCur                int
	bootIn                 string
	mode                   string // "", "disk", "part" or "reinstall"
	luksIn                 string
	existing               string // reinstall: the checked disk password
	homeUsers              []string
	checking               bool
	note                   []string
	noteRed                bool

	// steps 2 to 5
	host, user, home string
	gitName, gitMail string
	pw, pw2          string
	same             bool
	lpw, lpw2        string
	zone, kbd        *picker
	confirm          string
	layoutLoaded     string
	keymap           string // console keymap loaded for the chosen layout

	// step 7
	job     *Job
	phases  []string
	phaseAt []time.Time // when each phase started
	runAt   time.Time   // when the install was confirmed
	doneAt  time.Time
	details []string
	spin    int
	done    bool
	code    int
	killAsk bool
	status  string

	// the package download during the questions
	pf        Prefetch
	pfPolling bool
}

// New builds the model. Call Load before showing it.
func New(be Backend, dry bool, t0 time.Time) *Model {
	return &Model{be: be, dry: dry, t0: t0, w: 80, h: 25, same: true, host: "just-os"}
}

// Load reads disks, time zones and keyboard layouts.
func (m *Model) Load() error {
	d, err := m.be.Disks()
	if err != nil {
		return err
	}
	m.disks = d
	m.offline = m.be.Offline()
	zones := m.be.Zones()
	m.zone = newPicker(zones, zones, DefaultZone)
	var codes, shown []string
	for _, l := range m.be.Layouts() {
		codes = append(codes, l.Code)
		shown = append(shown, fmt.Sprintf("%-10s %s", l.Code, l.Desc))
	}
	m.kbd = newPicker(codes, shown, DefaultLayout)
	return nil
}

func (m *Model) Init() tea.Cmd { return m.netCheck() }

// Render draws the screen into a w x h string (used by View and --once).
func (m *Model) Render(w, h int) string { return m.render(w, h) }

func (m *Model) View() tea.View {
	v := tea.NewView(m.render(m.w, m.h))
	v.AltScreen = true
	return v
}

// ---- pick lists with search ----

type picker struct {
	keys, shown []string
	query       string
	searching   bool
	cur         int // index into vis()
	sel         string
}

func newPicker(keys, shown []string, def string) *picker {
	p := &picker{keys: keys, shown: shown}
	if len(keys) > 0 {
		p.sel = keys[0]
		for i, k := range keys {
			if k == def {
				p.sel, p.cur = k, i
			}
		}
	}
	return p
}

func (p *picker) vis() []int {
	q := strings.ToLower(p.query)
	var out []int
	for i, s := range p.shown {
		if q == "" || strings.Contains(strings.ToLower(s), q) {
			out = append(out, i)
		}
	}
	return out
}

func (p *picker) sync() {
	if v := p.vis(); len(v) > 0 {
		p.cur = max(0, min(p.cur, len(v)-1))
		p.sel = p.keys[v[p.cur]]
	}
}

func (p *picker) setQuery(q string) {
	p.query, p.cur = q, 0
	p.sync()
}

// clear drops the filter and puts the cursor on the chosen entry.
func (p *picker) clear() {
	p.query, p.searching = "", false
	for i, k := range p.keys {
		if k == p.sel {
			p.cur = i
		}
	}
}

func (p *picker) move(d int) {
	p.cur += d
	p.sync()
}

func (p *picker) selShown() string {
	for i, k := range p.keys {
		if k == p.sel {
			return p.shown[i]
		}
	}
	return p.sel
}

// ---- answers ----

func (m *Model) answers() Answers {
	return Answers{
		Mode: m.mode, Disk: m.disk.Path, Part: m.part.Path, ESP: m.esp.Path,
		ClearESP: m.clearESP && m.mode != "disk",
		Hostname: m.host, User: m.user, Password: m.pw,
		SamePass: m.same, DiskPassword: m.lpw, ExistingPass: m.existing,
		Timezone: m.zone.sel, Layout: m.kbd.sel, HomeURL: strings.TrimSpace(m.home),
		GitName: strings.TrimSpace(m.gitName), GitEmail: strings.TrimSpace(m.gitMail),
	}
}

// ---- update ----

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyPressMsg:
		if m.step == stNet {
			return m.netKey(msg)
		}
		return m.key(msg)
	case onlineMsg, scanMsg, wconnMsg, netNextMsg:
		return m.netUpdate(msg)
	case tea.PasteMsg:
		if m.step == stNet && m.np == npPass {
			m.npw = append(m.npw, []rune(strings.TrimSpace(msg.Content))...)
			return m, nil
		}
		if f := m.field(); f != nil {
			*f += strings.ReplaceAll(strings.ReplaceAll(msg.Content, "\r", ""), "\n", "")
		}
	case cfdiskMsg:
		return m, func() tea.Msg {
			d, err := m.be.Disks()
			return disksMsg{d, err}
		}
	case disksMsg:
		if msg.err != nil {
			m.note, m.noteRed = []string{msg.err.Error()}, true
			return m, nil
		}
		m.disks = msg.d
		m.dCur = max(0, min(m.dCur, len(m.disks)-1))
		m.dsub, m.pCur = dPick, 0
		for i, d := range m.disks {
			if d.Path == m.disk.Path {
				m.disk, m.dCur, m.dsub = d, i, dMode
			}
		}
	case luksMsg:
		m.checking = false
		m.luksIn = ""
		if msg.err != nil {
			m.note, m.noteRed = []string{msg.err.Error()}, true
			return m, nil
		}
		m.mode, m.homeUsers = "reinstall", msg.users
		m.gotoStep(stNames, false)
	case lineMsg:
		l := strings.TrimRight(string(msg), " \t")
		switch {
		case strings.HasPrefix(l, "==> "):
			m.phases = append(m.phases, strings.TrimPrefix(l, "==> "))
			m.phaseAt = append(m.phaseAt, time.Now())
			m.details = nil // the details belong to the step before
		case strings.TrimSpace(l) != "":
			m.details = append(m.details, l)
			if len(m.details) > 200 {
				m.details = m.details[100:]
			}
		}
		return m, m.waitCmd()
	case doneMsg:
		m.done, m.code, m.doneAt = true, int(msg), time.Now()
	case pfMsg:
		m.pf = Prefetch(msg)
		if m.pf.State == "" || m.pf.State == "running" {
			return m, m.pollPrefetch()
		}
		m.pfPolling = false
	case tickMsg:
		if m.step == stRun && !m.done || m.netBusy() {
			m.spin++
			return m, tick()
		}
	}
	return m, nil
}

// startPrefetch starts the package download once the network is up (again
// after coming back to the network screen: it does nothing while it runs or
// when it is done) and polls its state every second.
func (m *Model) startPrefetch() tea.Cmd {
	if m.offline {
		return nil
	}
	m.be.Prefetch()
	if m.pfPolling {
		return nil
	}
	m.pfPolling = true
	return m.pollPrefetch()
}

func (m *Model) pollPrefetch() tea.Cmd {
	be := m.be
	return tea.Tick(prefetchEvery, func(time.Time) tea.Msg { return pfMsg(be.PrefetchStatus()) })
}

func tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) waitCmd() tea.Cmd {
	job := m.job
	return func() tea.Msg {
		l, ok := <-job.Lines
		if !ok {
			return doneMsg(job.Wait())
		}
		return lineMsg(l)
	}
}

// field returns the text field that has the focus, or nil.
func (m *Model) field() *string {
	switch m.step {
	case stDisk:
		switch m.dsub {
		case dPass:
			return &m.luksIn
		case dBootAsk:
			return &m.bootIn
		}
	case stNames:
		return [...]*string{&m.host, &m.user}[m.focus]
	case stPass:
		return [...]*string{&m.pw, &m.pw2, nil, &m.lpw, &m.lpw2}[m.focus]
	case stHome:
		return [...]*string{&m.home, &m.gitName, &m.gitMail}[m.focus]
	case stSummary:
		return &m.confirm
	}
	return nil
}

func (m *Model) searching() bool {
	return m.step == stRegion && m.cur().searching
}

func (m *Model) cur() *picker {
	if m.focus == 0 {
		return m.zone
	}
	return m.kbd
}

// nItems is the number of focus stops in the current step.
func (m *Model) nItems() int {
	switch m.step {
	case stNames, stRegion:
		return 2
	case stHome:
		return 3
	case stPass:
		switch {
		case m.mode == "reinstall":
			return 2
		case m.same:
			return 3
		}
		return 5
	}
	return 1
}

func (m *Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := msg.String()
	if m.step == stRun {
		return m.runKey(s)
	}
	if s == "ctrl+c" {
		return m, tea.Quit
	}
	if m.checking {
		return m, nil
	}
	txt := msg.Key().Text
	if m.step == stRegion {
		return m.regionKey(s, txt)
	}
	if f := m.field(); f != nil {
		switch s {
		case "enter", "tab":
			return m.next()
		case "esc", "shift+tab":
			return m.back()
		case "backspace":
			if r := []rune(*f); len(r) > 0 {
				*f = string(r[:len(r)-1])
			}
		case "ctrl+u":
			*f = ""
		default:
			if txt != "" && !strings.ContainsAny(txt, "\r\n\x1b") {
				*f += txt
			}
		}
		return m, nil
	}
	if m.step == stDisk {
		return m.diskKey(s)
	}
	switch s {
	case "q":
		return m, tea.Quit
	case "enter", "tab":
		return m.next()
	case "esc", "shift+tab":
		return m.back()
	case "space", " ", "left", "right", "y", "n", "h", "l":
		if m.step == stPass && m.focus == 2 {
			m.same = !m.same
			if s == "y" {
				m.same = true
			} else if s == "n" {
				m.same = false
			}
		}
	}
	return m, nil
}

func (m *Model) regionKey(s, txt string) (tea.Model, tea.Cmd) {
	p := m.cur()
	if p.searching {
		switch s {
		case "enter":
			p.searching = false
		case "esc":
			p.clear()
		case "up", "ctrl+p":
			p.move(-1)
		case "down", "ctrl+n":
			p.move(1)
		case "tab":
			p.searching = false
			return m.next()
		case "backspace":
			if r := []rune(p.query); len(r) > 0 {
				p.setQuery(string(r[:len(r)-1]))
			}
		case "ctrl+u":
			p.setQuery("")
		default:
			if txt != "" {
				p.setQuery(p.query + txt)
			}
		}
		return m, nil
	}
	switch s {
	case "/":
		p.searching = true
	case "q":
		return m, tea.Quit
	case "j", "down", "ctrl+n":
		p.move(1)
	case "k", "up", "ctrl+p":
		p.move(-1)
	case "pgdown":
		p.move(10)
	case "pgup":
		p.move(-10)
	case "enter", "tab":
		return m.next()
	case "esc":
		if p.query != "" {
			p.clear()
			return m, nil
		}
		return m.back()
	case "shift+tab":
		return m.back()
	}
	return m, nil
}

func (m *Model) next() (tea.Model, tea.Cmd) {
	switch m.step {
	case stDisk:
		return m.diskKey("enter")
	case stSummary:
		return m.start()
	}
	if m.focus < m.nItems()-1 {
		m.focus++
		return m, nil
	}
	if !m.validate() {
		return m, nil
	}
	if m.step == stRegion {
		m.applyKeymap()
	}
	m.gotoStep(m.step+1, false)
	return m, nil
}

func (m *Model) back() (tea.Model, tea.Cmd) {
	if m.step == stDisk {
		return m.diskKey("esc")
	}
	if m.focus > 0 {
		m.focus--
		return m, nil
	}
	if m.step == stRegion {
		m.applyKeymap()
	}
	m.gotoStep(m.step-1, true)
	return m, nil
}

func (m *Model) gotoStep(s int, fromBack bool) {
	m.step, m.tried, m.note, m.focus = s, false, nil, 0
	if fromBack {
		m.focus = m.nItems() - 1
		if s == stDisk {
			m.dsub = dPart
			if m.mode == "disk" {
				m.dsub = dMode
			}
			m.mode = ""
		}
	}
	if s == stNames && !fromBack && m.mode == "reinstall" && m.user == "" && len(m.homeUsers) == 1 {
		m.user = m.homeUsers[0]
	}
	if s == stSummary {
		m.confirm = ""
	}
}

// applyKeymap loads the console keymap of the chosen layout, so passwords are
// typed the way they will be at every start. Errors are ignored.
func (m *Model) applyKeymap() {
	if m.kbd == nil || m.kbd.sel == "" || m.kbd.sel == m.layoutLoaded {
		return
	}
	m.layoutLoaded = m.kbd.sel
	m.keymap = m.be.Loadkeys(m.kbd.sel)
}

// validate checks the step before it is left; it moves the focus to the first problem.
func (m *Model) validate() bool {
	m.tried = true
	switch m.step {
	case stNames:
		switch {
		case !ValidHost(m.host):
			m.focus = 0
		case !ValidUser(m.user):
			m.focus = 1
		default:
			return true
		}
		return false
	case stHome:
		if e := strings.TrimSpace(m.gitMail); e != "" && !ValidEmail(e) {
			m.focus = 2
			return false
		}
	case stPass:
		switch {
		case m.pw == "":
			m.focus = 0
		case m.pw != m.pw2:
			m.focus = 1
		case m.mode != "reinstall" && !m.same && m.lpw == "":
			m.focus = 3
		case m.mode != "reinstall" && !m.same && m.lpw != m.lpw2:
			m.focus = 4
		default:
			return true
		}
		return false
	}
	return true
}

// ---- step 1 ----

func (m *Model) diskKey(s string) (tea.Model, tea.Cmd) {
	n := 0
	switch m.dsub {
	case dPick:
		n = len(m.disks)
	case dMode:
		n = 3
	case dPart:
		n = len(m.disk.Parts)
	case dKind, dBoot:
		n = 2
	}
	cur := [...]*int{&m.dCur, &m.mCur, &m.pCur, &m.kCur, &m.kCur, &m.bootCur, &m.bootCur}[m.dsub]
	switch s {
	case "q":
		if m.dsub != dPass {
			return m, tea.Quit
		}
	case "j", "down", "ctrl+n":
		if *cur < n-1 {
			*cur++
		}
	case "tab":
		return m.diskEnter()
	case "k", "up", "ctrl+p":
		if *cur > 0 {
			*cur--
		}
	case "r":
		if m.dsub == dPick {
			if d, err := m.be.Disks(); err == nil {
				m.disks = d
				m.dCur = max(0, min(m.dCur, len(d)-1))
			}
		}
	case "esc", "shift+tab":
		m.note = nil
		switch {
		case m.dsub == dBootAsk:
			m.dsub = dBoot
		case m.dsub == dBoot:
			m.clearESP = false
			m.dsub = dPart
			if m.part.IsLUKS() {
				m.dsub = dKind
			}
		case m.dsub == dPass:
			m.dsub = dBoot
		case m.dsub > dPick:
			m.dsub--
		}
	case "enter":
		return m.diskEnter()
	}
	return m, nil
}

// diskEnter handles Enter on each sub-screen of step 1.
func (m *Model) diskEnter() (tea.Model, tea.Cmd) {
	m.note = nil
	switch m.dsub {
	case dPick:
		if len(m.disks) == 0 {
			return m, nil
		}
		m.disk, m.dsub, m.mCur = m.disks[m.dCur], dMode, 0
	case dMode:
		switch m.mCur {
		case 0:
			m.mode, m.part, m.esp, m.clearESP = "disk", Part{}, Part{}, false
			m.gotoStep(stNames, false)
		case 1:
			if len(m.disk.Parts) == 0 {
				m.note, m.noteRed = []string{"This disk has no partitions yet.", `Choose "Edit partitions first (cfdisk)" to make one.`}, false
				return m, nil
			}
			m.dsub, m.pCur = dPart, 0
		case 2:
			return m, tea.ExecProcess(m.be.CfdiskCmd(m.disk.Path), func(error) tea.Msg { return cfdiskMsg{} })
		}
	case dPart:
		p := m.disk.Parts[m.pCur]
		switch {
		case p.IsESP():
			m.note, m.noteRed = []string{"This is the boot partition. It is reused for booting and cannot be installed into."}, false
		case p.Size < MinPart:
			m.note, m.noteRed = []string{fmt.Sprintf("%s is too small: it needs at least %s.", Human(p.Size), Human(MinPart))}, false
		case p.IsLUKS():
			m.part, m.dsub, m.kCur = p, dKind, 0
		default:
			m.part = p
			m.finishPart("part")
		}
	case dKind:
		if m.kCur == 0 {
			m.finishPart("part")
		} else {
			m.finishPart("reinstall")
		}
	case dBoot:
		if m.bootCur == 0 {
			if m.espWhy != "" {
				m.note, m.noteRed = []string{"It cannot be kept: " + m.espWhy + ". Erase it, or press Esc to go back."}, false
				return m, nil
			}
			m.clearESP = false
			m.bootDone()
		} else {
			if m.clearWhy != "" {
				m.note, m.noteRed = []string{"It cannot be erased: " + m.clearWhy + "."}, false
				return m, nil
			}
			m.dsub, m.bootIn = dBootAsk, ""
		}
	case dBootAsk:
		if strings.TrimSpace(m.bootIn) != m.esp.Path {
			m.note, m.noteRed = []string{"That is not " + m.esp.Path + ". Nothing was changed."}, true
			return m, nil
		}
		m.clearESP = true
		m.bootDone()
	case dPass:
		if m.luksIn == "" {
			return m, nil
		}
		m.checking = true
		m.existing = m.luksIn
		part, pass := m.part.Path, m.luksIn
		return m, func() tea.Msg {
			u, err := m.be.CheckLUKS(part, pass)
			return luksMsg{u, err}
		}
	}
	return m, nil
}

// finishPart goes on to the boot partition screen once the disk has one.
func (m *Model) finishPart(mode string) {
	if m.pickESP(mode == "reinstall") {
		m.pend, m.dsub, m.bootCur, m.clearESP, m.bootIn = mode, dBoot, 0, false, ""
	}
}

// bootDone leaves the boot partition screen: to the disk password
// (reinstall) or to the names.
func (m *Model) bootDone() {
	m.note = nil
	if m.pend == "reinstall" {
		m.dsub = dPass
		return
	}
	m.mode = "part"
	m.gotoStep(stNames, false)
}

// pickESP looks for the boot partition of the disk: the first one that can be
// kept as it is, else the first one. It sets espWhy (why it cannot be kept)
// and clearWhy (why it cannot be erased); both empty means either works. It
// returns false, with a note, only when the disk has none.
func (m *Model) pickESP(reinstall bool) bool {
	esps := m.disk.ESPs()
	if len(esps) == 0 {
		m.note = []string{"This disk has no boot partition (EFI System) to use.",
			`Press Esc, then "Edit partitions first (cfdisk)" to add one of about 2 GiB, or erase the whole disk.`}
		m.noteRed = false
		return false
	}
	found := false
	for _, e := range esps {
		info, err := m.be.CheckESP(e.Path)
		keep, clear := "", ""
		if err != nil { // unreadable (damaged, not formatted): erasing it may be the way out
			keep = fmt.Sprintf("it cannot be read (%v)", err)
			info = ESPInfo{}
		} else if ok, why := ESPVerdict(info, reinstall, false); !ok {
			keep = why
		}
		info.Size = e.Size
		if ok, why := ESPVerdict(info, reinstall, true); !ok {
			clear = why
		}
		if !found || (m.espWhy != "" && keep == "") {
			m.esp, m.espInfo, m.espWhy, m.clearWhy, found = e, info, keep, clear, true
		}
	}
	return true
}

// ---- step 7 ----

func (m *Model) start() (tea.Model, tea.Cmd) {
	a := m.answers()
	if m.confirm != a.Confirm() {
		m.tried = true
		return m, nil
	}
	env := a.Env()
	if m.dry {
		m.dryEnv = MaskEnv(env)
		return m, tea.Quit
	}
	job, err := m.be.Start(env)
	m.step, m.runAt = stRun, time.Now()
	if err != nil {
		m.done, m.code = true, 1
		m.details = []string{err.Error()}
		return m, nil
	}
	m.job = job
	return m, tea.Batch(m.waitCmd(), tick())
}

func (m *Model) runKey(s string) (tea.Model, tea.Cmd) {
	switch {
	case s == "ctrl+c":
		if m.done {
			return m, tea.Quit
		}
		if m.killAsk {
			m.job.Kill()
			return m, tea.Quit
		}
		m.killAsk = true
		return m, nil
	case s == "q" && m.done:
		return m, tea.Quit
	case s == "r" && m.done && m.code == 0:
		if err := m.be.Reboot(); err != nil {
			m.status = err.Error()
			return m, nil
		}
		return m, tea.Quit
	}
	m.killAsk = false
	return m, nil
}

// ---- view ----

func fg(s string) string     { return style.Text(s, style.Fg, nil, false) }
func bold(s string) string   { return style.Text(s, style.Fg, nil, true) }
func muted(s string) string  { return style.Text(s, style.Muted, nil, false) }
func red(s string) string    { return style.Text(s, style.Red, nil, false) }
func green(s string) string  { return style.Text(s, style.Green, nil, false) }
func yellow(s string) string { return style.Text(s, style.Yellow, nil, false) }

func bar(sel bool) string {
	if sel {
		return style.Text("▌ ", style.Blue, nil, false)
	}
	return "  "
}

func (m *Model) render(termW, termH int) string {
	if termH < 14 || termW < 50 {
		return "terminal too small (needs 50x14)"
	}
	bw, bh := min(termW, 100), min(termH, 34)
	iw := bw - 4
	room := bh - 6
	right := fmt.Sprintf("%d/%d", m.step+1, nCounted)
	if m.step == stRun {
		switch {
		case !m.done:
			right = "installing"
		case m.code == 0:
			right = "done"
		default:
			right = "failed"
		}
	}
	var content []string
	var help string
	switch m.step {
	case stNet:
		content, help = m.viewNet(iw, room)
	case stDisk:
		content, help = m.viewDisk(iw, room)
	case stNames:
		content, help = m.viewNames(iw)
	case stPass:
		content, help = m.viewPass(iw)
	case stRegion:
		content, help = m.viewRegion(iw, room)
	case stHome:
		content, help = m.viewHome(iw)
	case stSummary:
		content, help = m.viewSummary(iw, room)
	default:
		content, help = m.viewRun(iw, room)
	}
	if len(content) > room {
		content = content[:room]
	}
	for len(content) < room {
		content = append(content, "")
	}
	lines := append([]string{style.Rule("Install just-os", right, iw), ""}, content...)
	lines = append(lines, m.statusLine(), help)
	box := style.Box(lines, bw, bh)
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, box)
}

func (m *Model) statusLine() string {
	switch {
	case m.killAsk:
		return yellow("Press ctrl+c again to stop the install")
	case m.status != "":
		return red(m.status)
	}
	if m.offline {
		return muted("Offline install: the packages are on the stick")
	}
	return muted(m.pf.Line())
}

// window returns the first and last+1 index of the part of n rows that shows cur in room rows.
func window(n, cur, room int) (int, int) {
	room = max(room, 1)
	if n <= room {
		return 0, n
	}
	first := max(0, min(cur-room/2, n-room))
	return first, first + room
}

func (m *Model) noteLines(iw int) []string {
	var out []string
	for _, l := range m.note {
		l = ansi.Wordwrap(l, iw-2, "")
		for _, l := range strings.Split(l, "\n") {
			if m.noteRed {
				out = append(out, red(l))
			} else {
				out = append(out, yellow(l))
			}
		}
	}
	if len(out) > 0 {
		out = append([]string{""}, out...)
	}
	return out
}

func diskTitle(d Disk) string {
	s := d.Path + "  " + Human(d.Size)
	if d.Model != "" {
		s += "  " + d.Model
	}
	return s
}

func partLine(p Part) string {
	fs := p.FS
	if fs == "" {
		fs = "-"
	}
	s := fmt.Sprintf("%-14s %10s  %-12s", p.Path, Human(p.Size), fs)
	if n := p.Name(); n != "" {
		s += " " + n
	}
	return s
}

func (m *Model) viewDisk(iw, room int) ([]string, string) {
	var out []string
	var help string
	switch m.dsub {
	case dPick:
		out = []string{bold("Disk"), muted("Pick the disk to install on."), ""}
		if len(m.disks) == 0 {
			out = append(out, red("No disk found."), muted("Press r to look again."))
		}
		a, b := window(len(m.disks), m.dCur, room-4)
		for i := a; i < b; i++ {
			out = append(out, bar(i == m.dCur)+style.Text(diskTitle(m.disks[i]), style.Fg, nil, i == m.dCur))
		}
		help = style.Help("j/k", "move", style.Enter, "next", "r", "rescan", "q", "quit")
	case dMode:
		out = []string{bold("Disk  ") + fg(diskTitle(m.disk)), ""}
		opts := [][2]string{
			{"Erase the whole disk", "Everything on it is lost. New 2 GiB boot partition, encrypted system."},
			{"Install into one partition, keep the others", "The partition you pick is erased. The other partitions stay as they are."},
			{"Edit partitions first (cfdisk)", "Make room, resize or add partitions, then come back here."},
		}
		for i, o := range opts {
			out = append(out, bar(i == m.mCur)+style.Text(o[0], style.Fg, nil, i == m.mCur), "  "+muted(o[1]), "")
		}
		help = style.Help("j/k", "move", style.Enter, "choose", "esc", "back", "q", "quit")
	case dPart:
		out = []string{bold("Partition  ") + muted("on "+m.disk.Path), muted("Pick the partition to erase and install into. The others are kept."), ""}
		a, b := window(len(m.disk.Parts), m.pCur, room-3-len(m.noteLines(iw)))
		for i := a; i < b; i++ {
			p := m.disk.Parts[i]
			line := partLine(p)
			sel := i == m.pCur
			switch {
			case p.IsESP():
				out = append(out, bar(sel)+muted(line+"  (boot partition)"))
			case p.Size < MinPart:
				out = append(out, bar(sel)+muted(line+"  (too small)"))
			default:
				out = append(out, bar(sel)+style.Text(line, style.Fg, nil, sel))
			}
		}
		help = style.Help("j/k", "move", style.Enter, "pick", "esc", "back", "q", "quit")
	case dKind:
		out = []string{bold("Partition  ") + fg(partLine(m.part)), muted("It is encrypted. What should happen to it?"), ""}
		opts := [][2]string{
			{"Erase it and install a new system", "Everything on it is lost."},
			{"Reinstall, keep my files", "For a partition that holds just-os. Asks for its current disk password."},
		}
		for i, o := range opts {
			out = append(out, bar(i == m.kCur)+style.Text(o[0], style.Fg, nil, i == m.kCur), "  "+muted(o[1]), "")
		}
		help = style.Help("j/k", "move", style.Enter, "choose", "esc", "back", "q", "quit")
	case dBoot:
		out = []string{bold("Boot partition  ") + fg(m.esp.Path+"  "+Human(m.esp.Size)), muted("It holds the boot loaders of the systems on this disk."), ""}
		out = append(out, m.espContents(iw)...)
		out = append(out, "")
		keep, wipe := "Keep it, add just-os next to what is there", "Erase it first (format it, start empty)"
		keepNote, wipeNote := "Nothing on it is touched.", "Removes the boot loaders of every other system on this disk, Windows too."
		if m.espWhy != "" {
			keepNote = "Not possible: " + m.espWhy + "."
		}
		if m.clearWhy != "" {
			wipeNote = "Not possible: " + m.clearWhy + "."
		}
		for i, o := range [][2]string{{keep, keepNote}, {wipe, wipeNote}} {
			why := m.espWhy
			if i == 1 {
				why = m.clearWhy
			}
			title := style.Text(o[0], style.Fg, nil, i == m.bootCur)
			if why != "" {
				title = muted(o[0])
			}
			note := muted(o[1])
			if i == 1 && why == "" {
				note = yellow(o[1])
			}
			out = append(out, bar(i == m.bootCur)+title, "  "+note, "")
		}
		help = style.Help("j/k", "move", style.Enter, "choose", "esc", "back", "q", "quit")
	case dBootAsk:
		out = []string{red("Erase the boot partition " + m.esp.Path + "?"), ""}
		out = append(out, m.espContents(iw)...)
		out = append(out, "", fg("It is formatted: all of this is deleted. Other systems on this disk"),
			fg("will not start until their boot loader is installed again."), "",
			muted("Type ")+bold(m.esp.Path)+muted(" to erase it:"), bar(true)+m.inputText(m.bootIn, false, true))
		help = style.Help("type", "confirm", style.Enter, "erase", "esc", "back", "ctrl+c", "quit")
	case dPass:
		out = []string{bold("Current disk password of " + m.part.Path), muted("It is checked now, then used for the install."), ""}
		out = append(out, bar(true)+m.inputText(m.luksIn, true, true), "",
			muted("Keyboard: "+m.be.CurrentKeymap()))
		if m.checking {
			out = append(out, "", muted("Checking the password and the disk ..."))
		}
		help = style.Help(style.Enter, "check", "esc", "back", "ctrl+c", "quit")
	}
	return append(out, m.noteLines(iw)...), help
}

// espContents says what the boot partition holds: its boot loader folders
// (EFI/...) and the kernels at its root.
func (m *Model) espContents(iw int) []string {
	i := m.espInfo
	var out []string
	add := func(s string) {
		for _, l := range strings.Split(ansi.Wordwrap(s, iw-2, ""), "\n") {
			out = append(out, fg(l))
		}
	}
	if len(i.Dirs) == 0 {
		add("Boot loaders (EFI/): none found")
	} else {
		add("Boot loaders (EFI/): " + strings.Join(i.Dirs, ", "))
	}
	if len(i.Kernels) > 0 {
		add("Kernels: " + strings.Join(i.Kernels, ", "))
	}
	if i.Size > 0 && i.Free > 0 {
		out = append(out, muted(Human(i.Free)+" free of "+Human(i.Size)))
	}
	return out
}

// inputText draws the value of a field with the cursor.
func (m *Model) inputText(v string, mask, focus bool) string {
	if mask {
		v = strings.Repeat(style.Bullet, len([]rune(v)))
	}
	if focus {
		return fg(v) + style.Text(style.Cursor, style.Blue, nil, false)
	}
	if v == "" {
		return muted("-")
	}
	return fg(v)
}

// fieldLine is one labelled field on one line.
func (m *Model) fieldLine(label, v string, mask, focus bool) string {
	l := style.Text(fmt.Sprintf("%-20s", label), style.Muted, nil, false)
	if focus {
		l = style.Text(fmt.Sprintf("%-20s", label), style.Fg, nil, true)
	}
	return bar(focus) + l + m.inputText(v, mask, focus)
}

func (m *Model) viewNames(iw int) ([]string, string) {
	out := []string{bold("Names"), muted("The computer name shows on your network. The user is you; it can use sudo."), ""}
	out = append(out, m.fieldLine("Computer name", m.host, false, m.focus == 0))
	if (m.tried || m.host != "") && !ValidHost(m.host) {
		out = append(out, "  "+yellow(HostRule))
	}
	out = append(out, "", m.fieldLine("User name", m.user, false, m.focus == 1))
	if (m.tried || m.user != "") && !ValidUser(m.user) {
		out = append(out, "  "+yellow(UserRule))
	}
	if m.mode == "reinstall" {
		name := "NAME"
		if len(m.homeUsers) == 1 {
			name = m.homeUsers[0]
		}
		out = append(out, "")
		for _, l := range strings.Split(ansi.Wordwrap("Your files in /home/"+name+" are kept; use the same name to keep them as your home.", iw-2, ""), "\n") {
			out = append(out, muted(l))
		}
		if len(m.homeUsers) > 1 {
			out = append(out, muted("Found in /home: "+strings.Join(m.homeUsers, ", ")))
		}
	}
	return out, style.Help("type", "edit", style.Enter+"/tab", "next", "esc", "back", "ctrl+c", "quit")
}

func (m *Model) viewPass(iw int) ([]string, string) {
	out := []string{bold("Password for " + m.user), muted("Used to log in and for sudo."),
		muted("Typed with the " + m.kbd.sel + " layout, as at every start."), ""}
	out = append(out, m.fieldLine("Password", m.pw, true, m.focus == 0))
	if m.tried && m.pw == "" {
		out = append(out, "  "+yellow("The password cannot be empty."))
	}
	out = append(out, m.fieldLine("Again", m.pw2, true, m.focus == 1))
	if m.pw2 != "" && m.pw != m.pw2 || m.tried && m.pw != m.pw2 {
		out = append(out, "  "+yellow("The two passwords are not the same."))
	}
	out = append(out, "")
	if m.mode == "reinstall" {
		out = append(out, muted("Disk password: unchanged (the one you typed in step 1)"))
		return out, style.Help("type", "edit", style.Enter+"/tab", "next", "esc", "back", "ctrl+c", "quit")
	}
	box := "[ ]"
	if m.same {
		box = "[x]"
	}
	out = append(out, bar(m.focus == 2)+style.Text(box+" Use the same password for the disk", style.Fg, nil, m.focus == 2))
	out = append(out, "  "+muted("The disk password is asked at every start, before the system boots."))
	if !m.same {
		out = append(out, "", m.fieldLine("Disk password", m.lpw, true, m.focus == 3))
		if m.tried && m.lpw == "" {
			out = append(out, "  "+yellow("The disk password cannot be empty."))
		}
		out = append(out, m.fieldLine("Again", m.lpw2, true, m.focus == 4))
		if m.lpw2 != "" && m.lpw != m.lpw2 || m.tried && m.lpw != m.lpw2 {
			out = append(out, "  "+yellow("The two passwords are not the same."))
		}
	}
	h := style.Help("type", "edit", style.Enter+"/tab", "next", "esc", "back", "ctrl+c", "quit")
	if m.focus == 2 {
		h = style.Help("space", "change", style.Enter+"/tab", "next", "esc", "back", "q", "quit")
	}
	return out, h
}

func (m *Model) viewRegion(iw, room int) ([]string, string) {
	out := []string{bold("Time zone and keyboard")}
	row := func(i int, label, val string) string {
		l := style.Text(fmt.Sprintf("%-16s", label), style.Muted, nil, false)
		if m.focus == i {
			l = style.Text(fmt.Sprintf("%-16s", label), style.Fg, nil, true)
		}
		return bar(m.focus == i) + l + fg(val)
	}
	out = append(out, row(0, "Time zone", m.zone.selShown()), row(1, "Keyboard layout", m.kbd.selShown()), "")
	p := m.cur()
	switch {
	case p.searching:
		out = append(out, style.Text("/ ", style.Blue, nil, true)+fg(p.query)+style.Text(style.Cursor, style.Blue, nil, false))
	case p.query != "":
		out = append(out, style.Text("/ ", style.Blue, nil, true)+fg(p.query)+muted("  (esc clears)"))
	default:
		what := "time zone"
		if m.focus == 1 {
			what = "keyboard layout"
		}
		out = append(out, muted("Choosing the "+what+". Press / to search."))
	}
	vis := p.vis()
	if len(vis) == 0 {
		out = append(out, red("Nothing found."))
	}
	a, b := window(len(vis), p.cur, room-len(out))
	for i := a; i < b; i++ {
		sel := i == p.cur
		out = append(out, bar(sel)+style.Text(p.shown[vis[i]], style.Fg, nil, sel))
	}
	help := style.Help("j/k", "move", "/", "search", style.Enter, "next", "esc", "back", "q", "quit")
	if p.searching {
		help = style.Help("type", "search", style.UpDown, "move", style.Enter, "done", "esc", "clear")
	}
	return out, help
}

func (m *Model) viewHome(iw int) ([]string, string) {
	hint := []string{muted("jos-home is the git repo with your own setup. Empty: add it later with jos sync URL.")}
	if m.offline {
		hint = []string{muted("jos-home is the git repo with your own setup. It needs the network, so it is applied"),
			muted("at your first login, once the new system is online. Empty: add it later with jos sync URL.")}
	}
	out := append([]string{bold("Your setup (optional)")}, hint...)
	out = append(out, "",
		m.fieldLine("jos-home URL", m.home, false, m.focus == 0), "",
		muted("Git needs a name and email to save commits. Empty: set them later."),
		m.fieldLine("Git name", m.gitName, false, m.focus == 1),
		m.fieldLine("Git email", m.gitMail, false, m.focus == 2))
	if e := strings.TrimSpace(m.gitMail); e != "" && (m.tried || strings.Contains(e, "@")) && !ValidEmail(e) {
		out = append(out, "  "+yellow(EmailRule))
	}
	return out, style.Help("type", "edit", style.Enter+"/tab", "next", "esc", "back", "ctrl+c", "quit")
}

func (m *Model) viewSummary(iw, room int) ([]string, string) {
	a := m.answers()
	kv := func(k string, c color.Color, v string) string {
		return style.Text(fmt.Sprintf("%-11s", k), style.Muted, nil, false) + style.Text(v, c, nil, false)
	}
	out := []string{bold("Check this, then start"), ""}
	out = append(out, kv("Disk", style.Fg, diskTitle(m.disk)))
	var kept []Part
	for _, p := range m.disk.Parts {
		if p.Path != m.part.Path && p.Path != m.esp.Path {
			kept = append(kept, p)
		}
	}
	switch a.Mode {
	case "disk":
		out = append(out, kv("ERASED", style.Red, "everything on "+m.disk.Path), kv("Boot", style.Fg, "new 2 GiB boot partition"))
	case "part":
		out = append(out, kv("ERASED", style.Red, partLine(m.part)), m.bootSummary(kv, a))
	case "reinstall":
		out = append(out, kv("REBUILT", style.Red, "the system on "+m.part.Path),
			kv("KEPT", style.Green, "/home (your files), if you use the same user name"),
			m.bootSummary(kv, a))
	}
	if a.ClearESP {
		gone := "other systems' boot loaders on it go"
		if len(m.espInfo.Dirs) > 0 {
			gone += ": " + strings.Join(m.espInfo.Dirs, ", ")
		}
		out = append(out, kv("", style.Red, gone))
	}
	if a.Mode != "disk" {
		left := room - 9 - len(out)
		for i, p := range kept {
			if i >= max(left, 1)-1 && len(kept)-i > 1 {
				out = append(out, kv("", style.Green, fmt.Sprintf("and %d more partitions", len(kept)-i)))
				break
			}
			lead := ""
			if i == 0 {
				lead = "KEPT"
			}
			out = append(out, kv(lead, style.Green, partLine(p)))
		}
	}
	home := a.HomeURL
	if home == "" {
		home = "none"
	} else if m.offline {
		home += "  (applied at your first login, once online)"
	}
	out = append(out, "",
		kv("Computer", style.Fg, a.Hostname+"    user "+a.User),
		kv("Time zone", style.Fg, a.Timezone+"    keyboard "+a.Layout),
		kv("jos-home", style.Fg, home))
	if a.GitName != "" || a.GitEmail != "" {
		out = append(out, kv("Git", style.Fg, strings.TrimSpace(a.GitName+" <"+a.GitEmail+">")))
	}
	out = append(out, "")
	out = append(out, muted("Type ")+bold(a.Confirm())+muted(" to start:"))
	out = append(out, bar(true)+m.inputText(m.confirm, false, true))
	if m.tried && m.confirm != a.Confirm() {
		out = append(out, "  "+yellow("That is not "+a.Confirm()+". Nothing was changed."))
	}
	return out, style.Help("type", "confirm", style.Enter, "start", "esc", "back", "ctrl+c", "quit")
}

// bootSummary is the summary line of the boot partition.
func (m *Model) bootSummary(kv func(string, color.Color, string) string, a Answers) string {
	if a.ClearESP {
		return kv("ERASED", style.Red, a.ESP+" boot partition, formatted")
	}
	return kv("Boot", style.Fg, a.ESP+" (reused, not formatted)")
}

// Dur formats a duration for the progress view: 42s, 4m 12s, 1h 03m.
func Dur(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	switch {
	case s >= 3600:
		return fmt.Sprintf("%dh %02dm", s/3600, s/60%60)
	case s >= 60:
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	}
	return fmt.Sprintf("%ds", s)
}

// phaseDur is how long phase i took, or has run so far.
func (m *Model) phaseDur(i int) time.Duration {
	end := time.Now()
	switch {
	case i+1 < len(m.phaseAt):
		end = m.phaseAt[i+1]
	case m.done:
		end = m.doneAt
	}
	return end.Sub(m.phaseAt[i])
}

func (m *Model) viewRun(iw, room int) ([]string, string) {
	var out []string
	if m.done && m.code == 0 {
		out = append(out, green("Installed in "+Dur(m.doneAt.Sub(m.runAt))+". Remove the USB stick and press r to reboot."), "")
	} else if m.done {
		out = append(out, red("The install failed after "+Dur(m.doneAt.Sub(m.runAt))+"."), "")
	}
	// a phase line with its time at the right edge
	timed := func(i int, s string) string {
		d := Dur(m.phaseDur(i))
		return style.Fit(s, iw-2-len(d)-1) + " " + muted(d)
	}
	// the phases, newest last; keep the details and the footer in view
	nd := 3
	if m.done && m.code != 0 {
		nd = max(3, room/2)
	}
	nd = min(nd, len(m.details))
	avail := room - len(out) - nd - 2
	a := max(0, len(m.phases)-max(avail, 1))
	for i := a; i < len(m.phases); i++ {
		switch {
		case i == len(m.phases)-1 && !m.done:
			out = append(out, timed(i, style.Text(style.Spinner(m.spin), style.Blue, nil, false)+" "+fg(m.phases[i])))
		case i == len(m.phases)-1 && m.code != 0:
			out = append(out, timed(i, red(style.Cross+" "+m.phases[i])))
		default:
			out = append(out, timed(i, green(style.Check)+" "+fg(m.phases[i])))
		}
	}
	if len(m.phases) == 0 && !m.done {
		out = append(out, style.Text(style.Spinner(m.spin), style.Blue, nil, false)+" "+muted("Starting ..."))
	}
	if nd > 0 {
		out = append(out, "")
		for _, l := range m.details[len(m.details)-nd:] {
			if m.done && m.code != 0 {
				out = append(out, red(l))
			} else {
				out = append(out, muted(l))
			}
		}
	}
	if m.done && m.code != 0 {
		out = append(out, "", fg("Full log: /tmp/jos-install.log"))
	}
	help := style.Help("ctrl+c", "stop (asks twice)")
	switch {
	case m.done && m.code == 0:
		help = style.Help("r", "reboot", "q", "quit")
	case m.done:
		help = style.Help("q", "quit")
	}
	return out, help
}
