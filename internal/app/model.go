// Package app is larptop's UI: the Bubble Tea model, pages, alerts,
// health score and all the animated bits.
package app

import (
	"io"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"larptop/internal/sys"
	"larptop/internal/ui"
)

type Page int

const (
	PageHome Page = iota
	PageProcs
	PageNet
	PageGuard
	Page24h
	pageCount
)

var pageNames = [pageCount]string{"home", "procs", "net", "guard", "24h"}

// Options come from the command line.
type Options struct {
	NoIntro     bool
	Theme       string
	Profile     ui.Profile
	ForcedColor bool // the user picked the color mode; don't auto-upgrade
	Console     bool // running on the Linux console: we own its palette
	ASCII       bool
	Calm        bool
	Page        int
	FPS         int
	Transparent bool
	NoBell      bool
	Demo        string // fake a condition for screenshots: "battery", "hot"
	// Compat hands frames to Bubble Tea's renderer as text instead of
	// writing changed cells ourselves. Slower; only for odd terminals.
	Compat bool
	Out    io.Writer
}

type hit struct {
	r  ui.Rect
	fn func(x, y int) tea.Cmd
}

type frameMsg struct{ gen int }

type Model struct {
	opts    Options
	cfg     *Config
	state   *State
	th      *ui.Theme
	themeIx int
	g       *ui.Glyphs
	rend    ui.Renderer
	loc     *time.Location
	locName string
	user    string

	w, h          int
	cv, cvA, cvB  *ui.Canvas
	screen        *ui.Canvas // what the terminal shows (direct mode)
	outBuf        strings.Builder
	readyAt       time.Time   // don't draw before Bubble Tea has set up the screen
	repaints      []time.Time // full repaints owed after Bubble Tea touched the screen
	hits          []hit
	start, now    time.Time
	t             float64
	lastFrame     time.Time
	tickGen       int
	lastDataFrame float64

	snap      sys.Snapshot
	haveSnap  bool
	ts        sys.Tailscale
	haveTS    bool
	guard     sys.Guard
	haveGuard bool
	hist      sys.History
	haveHist  bool
	events    []sys.Event
	jstat     sys.JournalStatus
	haveJ     bool
	groups    []sys.ProcGroup

	s  seriesSet
	sp map[string]*ui.Spring

	health Health
	alerts alertTracker
	toasts []*toast
	mascot mascot

	intro *intro
	chill *chill
	trans *transition
	fx    fxState

	page        Page
	modal       modal
	procs       procsState
	h24         histState
	focused     bool
	calm        bool
	status      string
	statusUntil time.Time
	lastInput   time.Time
}

type seriesSet struct {
	cpu, mem, swap      *Series
	rx, tx, tsRx, tsTx  *Series
	rd, wr              *Series
	tcpu, tnvme, signal *Series
	bat                 *Series
	cores               []*Series
}

func New(opts Options, cfg *Config, st *State) *Model {
	m := &Model{opts: opts, cfg: cfg, state: st, start: time.Now(), focused: true}
	m.now, m.lastFrame, m.lastInput = m.start, m.start, m.start
	name := opts.Theme
	if name == "" {
		name = cfg.Theme
	}
	m.th, m.themeIx = ui.ThemeByName(name)
	switch {
	case opts.ASCII:
		m.g = &ui.ASCIIGlyphs
	case opts.Console:
		m.g = &ui.ConsoleGlyphs
	default:
		m.g = &ui.UnicodeGlyphs
	}
	m.rend.Profile = opts.Profile
	if opts.Console {
		m.rend.Palette = &m.th.Console
		m.rend.BoldBright = true
	}
	m.calm = opts.Calm || cfg.Calm
	tz, label := cfg.Timezone, cfg.TZLabel
	if tz == "" {
		tz, label = "Asia/Baghdad", "Baghdad"
	}
	if loc, err := time.LoadLocation(tz); err == nil {
		m.loc, m.locName = loc, label
	} else {
		m.loc, m.locName = time.Local, ""
	}
	if m.locName == "" {
		if i := strings.LastIndexByte(tz, '/'); i >= 0 {
			m.locName = strings.ReplaceAll(tz[i+1:], "_", " ")
		}
	}
	m.user = os.Getenv("USER")
	m.cv, m.cvA, m.cvB, m.screen = ui.NewCanvas(0, 0), ui.NewCanvas(0, 0), ui.NewCanvas(0, 0), ui.NewCanvas(0, 0)
	if m.opts.Out == nil {
		m.opts.Out = os.Stdout
	}
	m.readyAt = m.start.Add(200 * time.Millisecond)
	m.sp = map[string]*ui.Spring{}
	m.s = seriesSet{
		cpu: NewSeries(900), mem: NewSeries(900), swap: NewSeries(900),
		rx: NewSeries(900), tx: NewSeries(900), tsRx: NewSeries(900), tsTx: NewSeries(900),
		rd: NewSeries(900), wr: NewSeries(900), tcpu: NewSeries(900), tnvme: NewSeries(900),
		signal: NewSeries(900), bat: NewSeries(900),
	}
	m.procs = newProcsState()
	m.h24.cursor = -1
	if opts.Page >= 1 && opts.Page <= int(pageCount) {
		m.page = Page(opts.Page - 1)
	}
	sys.ProcsFast.Store(m.page == PageProcs)
	if !opts.NoIntro && cfg.IntroOn() {
		m.intro = newIntro(m)
	}
	m.mascot.nextBlink = 2
	m.alerts.init()
	return m
}

// Theme is used by main to set the console palette before starting.
func (m *Model) Theme() *ui.Theme { return m.th }

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.frame(time.Millisecond)}
	// Ask the terminal whether it does 24-bit color. The Linux console
	// doesn't understand the question, and we know its answer anyway.
	if !m.opts.ForcedColor && !m.opts.Console && m.rend.Profile != ui.TrueColor {
		cmds = append(cmds, tea.RequestCapability("RGB"), tea.RequestCapability("Tc"))
	}
	return tea.Batch(cmds...)
}

func (m *Model) frame(d time.Duration) tea.Cmd {
	gen := m.tickGen
	return tea.Tick(d, func(time.Time) tea.Msg { return frameMsg{gen} })
}

// kick restarts the frame loop at full speed, e.g. when new data arrives
// and bars need to glide to their new values.
func (m *Model) kick() tea.Cmd {
	m.tickGen++
	return m.frame(50 * time.Millisecond)
}

func (m *Model) fps() int {
	if m.opts.FPS > 0 {
		return m.opts.FPS
	}
	return 30
}

// busy means a big animation is running and needs full frame rate.
func (m *Model) busy() bool {
	if m.intro != nil || m.chill != nil || m.trans != nil {
		return true
	}
	for _, t := range m.toasts {
		if m.t-t.born < 0.5 || t.leaving {
			return true
		}
	}
	return m.modal != nil && m.t-m.modalOpened() < 0.3
}

// gliding means bars are still easing to new values.
func (m *Model) gliding() bool {
	for _, s := range m.sp {
		if s.Moving() {
			return true
		}
	}
	return false
}

// ambient means idle effects (shimmer, pulses, blinking) are on.
func (m *Model) ambient() bool { return !m.calm && m.focused }

func (m *Model) frameInterval() time.Duration {
	switch {
	case m.busy():
		return time.Second / time.Duration(m.fps())
	case m.gliding():
		return 50 * time.Millisecond
	case m.ambient():
		return 125 * time.Millisecond
	}
	return 500 * time.Millisecond
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, m.owe()
	case frameMsg:
		if msg.gen != m.tickGen {
			return m, nil
		}
		cmd := m.advance()
		return m, tea.Batch(cmd, m.frame(m.frameInterval()))
	case sys.SnapshotMsg:
		m.onSnapshot(msg.Snapshot)
		return m, tea.Batch(m.kick(), m.checkAlerts())
	case sys.TailscaleMsg:
		m.ts, m.haveTS = msg.Tailscale, true
		return m, m.checkAlerts()
	case sys.GuardMsg:
		m.onGuard(msg.Guard)
		return m, m.checkAlerts()
	case sys.EventsMsg:
		return m, m.onEvents(msg.Events, msg.Status)
	case sys.HistoryMsg:
		m.hist, m.haveHist = msg.History, true
		return m, nil
	case tea.KeyPressMsg:
		m.lastInput = m.now
		return m, tea.Batch(m.onKey(msg), m.kick())
	case tea.MouseClickMsg:
		m.lastInput = m.now
		return m, tea.Batch(m.onClick(msg.Mouse()), m.kick())
	case tea.MouseWheelMsg:
		m.lastInput = m.now
		return m, tea.Batch(m.onWheel(msg.Mouse()), m.kick())
	case tea.FocusMsg:
		m.focused = true
		return m, m.kick()
	case tea.BlurMsg:
		m.focused = false
	case tea.ColorProfileMsg:
		if !m.opts.ForcedColor && msg.Profile == colorprofile.TrueColor && !m.opts.Console {
			m.rend.Profile = ui.TrueColor
		}
	case execDoneMsg:
		m.flash(msg.text)
		return m, tea.Batch(m.kick(), m.owe())
	case repaintMsg:
		return m, nil
	case quitMsg:
		return m, tea.Quit
	}
	return m, nil
}

type quitMsg struct{}

type repaintMsg struct{}

// owe schedules full repaints a little after Bubble Tea has redrawn the
// screen itself (resize, coming back from a command), since its erase
// lands after our next frame.
func (m *Model) owe() tea.Cmd {
	if m.opts.Compat {
		return nil
	}
	now := time.Now()
	m.repaints = append(m.repaints, now.Add(150*time.Millisecond), now.Add(600*time.Millisecond))
	return tea.Batch(
		tea.Tick(160*time.Millisecond, func(time.Time) tea.Msg { return repaintMsg{} }),
		tea.Tick(610*time.Millisecond, func(time.Time) tea.Msg { return repaintMsg{} }),
	)
}

func (m *Model) resize(w, h int) {
	m.w, m.h = w, h
	m.cv.Resize(w, h)
	m.cvA.Resize(w, h)
	m.cvB.Resize(w, h)
	if m.chill != nil {
		m.chill.resize(w, h)
	}
}

// advance moves every animation forward by the time since the last frame.
func (m *Model) advance() tea.Cmd {
	now := time.Now()
	dt := now.Sub(m.lastFrame).Seconds()
	if dt > 0.25 {
		dt = 0.25
	}
	m.lastFrame, m.now = now, now
	m.t += dt
	for _, s := range m.sp {
		s.Step(dt)
	}
	var cmd tea.Cmd
	if m.intro != nil {
		if m.intro.step(m, dt) {
			m.intro = nil
		}
	}
	if m.chill != nil {
		m.chill.step(dt)
	}
	if m.trans != nil && m.t-m.trans.start >= transDur {
		m.trans = nil
	}
	m.stepToasts()
	m.mascot.update(m)
	m.fx.step(m)
	if mins := m.cfg.Screensaver; mins > 0 && m.chill == nil && m.intro == nil && m.modal == nil &&
		now.Sub(m.lastInput) > time.Duration(mins)*time.Minute {
		m.chill = newChill(m, true)
	}
	return cmd
}

// spring returns the named spring, creating it at 0.
func (m *Model) spring(name string) *ui.Spring {
	s, ok := m.sp[name]
	if !ok {
		s = &ui.Spring{}
		m.sp[name] = s
	}
	return s
}

func (m *Model) val(name string) float64 { return m.spring(name).Pos }

func (m *Model) flash(s string) {
	m.status = s
	m.statusUntil = m.now.Add(5 * time.Second)
}

func (m *Model) setPage(p Page) {
	if p == m.page {
		return
	}
	if m.ambient() || !m.calm {
		dir := 1
		if p < m.page {
			dir = -1
		}
		m.trans = &transition{from: m.page, start: m.t, dir: dir}
	}
	m.page = p
	sys.ProcsFast.Store(p == PageProcs)
}

func (m *Model) setTheme(i int) tea.Cmd {
	n := len(ui.Themes)
	m.themeIx = ((i % n) + n) % n
	m.th = ui.Themes[m.themeIx]
	m.cfg.Theme = m.th.Name
	_ = m.cfg.Save()
	m.flash("theme: " + m.th.Name)
	m.fx.glitch(m, 0.35)
	if m.opts.Console {
		m.rend.Palette = &m.th.Console
		return tea.Raw(ui.ConsolePalette(&m.th.Console))
	}
	return nil
}

func (m *Model) bg() ui.Color {
	if m.opts.Transparent {
		return ui.NoColor
	}
	return m.th.BG
}

func (m *Model) View() tea.View {
	if m.w <= 0 || m.h <= 0 {
		return tea.NewView("")
	}
	m.hits = m.hits[:0]
	m.draw(m.cv)
	var v tea.View
	if m.opts.Compat {
		v = tea.NewView(m.rend.Render(m.cv))
	} else {
		// Bubble Tea gets a constant view (so it stays quiet) and we write
		// the changed cells ourselves.
		v = tea.NewView(" ")
		if now := time.Now(); now.After(m.readyAt) {
			full := false
			for len(m.repaints) > 0 && !now.Before(m.repaints[0]) {
				full = true
				m.repaints = m.repaints[1:]
			}
			if m.screen.W == 0 {
				full = true
			}
			m.outBuf.Reset()
			m.rend.Diff(m.screen, m.cv, full, &m.outBuf)
			_, _ = io.WriteString(m.opts.Out, m.outBuf.String())
		}
	}
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.ReportFocus = true
	v.WindowTitle = "larptop · " + m.hostName()
	return v
}

func (m *Model) hostName() string {
	if m.haveSnap && m.snap.Host != "" {
		return m.snap.Host
	}
	h, _ := os.Hostname()
	return h
}

// Snapshot renders one frame to a string, for --snapshot and tests.
func (m *Model) Snapshot(w, h int) string {
	m.resize(w, h)
	m.intro = nil
	for _, s := range m.sp {
		s.Snap(s.Target)
	}
	m.mascot.update(m)
	m.draw(m.cv)
	return m.rend.Render(m.cv)
}

// Feed lets --snapshot push collected data straight into the model.
func (m *Model) Feed(msg tea.Msg) { m.Update(msg) }

func (m *Model) draw(c *ui.Canvas) {
	c.Clear(m.bg())
	switch {
	case m.intro != nil:
		m.drawIntro(c)
	case m.chill != nil:
		m.drawChill(c)
	default:
		m.drawScreen(c)
	}
}

// addHit registers a clickable area, only for the real screen canvas.
func (m *Model) addHit(c *ui.Canvas, r ui.Rect, fn func(x, y int) tea.Cmd) {
	if c == m.cv {
		m.hits = append(m.hits, hit{r, fn})
	}
}

func (m *Model) onClick(ms tea.Mouse) tea.Cmd {
	if m.intro != nil {
		m.intro.skip(m)
		return nil
	}
	if m.chill != nil {
		if !m.chill.auto || ms.Button == tea.MouseLeft {
			m.chill = nil
		}
		return nil
	}
	for i := len(m.hits) - 1; i >= 0; i-- {
		h := m.hits[i]
		if h.r.Contains(ms.X, ms.Y) {
			return h.fn(ms.X, ms.Y)
		}
	}
	if m.modal != nil {
		m.modal = nil
	}
	return nil
}

func (m *Model) onWheel(ms tea.Mouse) tea.Cmd {
	delta := 3
	if ms.Button == tea.MouseWheelUp {
		delta = -3
	}
	switch {
	case m.modal != nil:
		if s, ok := m.modal.(scroller); ok {
			s.scroll(delta)
		}
	case m.page == PageProcs:
		m.procs.move(m, delta)
	case m.page == Page24h:
		m.h24.move(m, delta/3)
	}
	return nil
}

func (m *Model) quit() tea.Cmd {
	_ = m.state.Save()
	return tea.Quit
}
