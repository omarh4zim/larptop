// larptop is a terminal monitor for a home Linux server: htop's job plus everything
// this box in particular needs watching (power, Wi-Fi, Tailscale, firewall,
// updates), with themes and too many animations.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"larptop/internal/app"
	"larptop/internal/sys"
	"larptop/internal/ui"

	_ "time/tzdata" // Baghdad time even without system zoneinfo
)

const version = "1.0.0"

func main() {
	var (
		noIntro     = flag.Bool("no-intro", false, "skip the boot animation")
		theme       = flag.String("theme", "", "color theme: neon, matrix, synthwave, amber, ice")
		color       = flag.String("color", "", "colors: auto, true, 256, 16")
		ascii       = flag.Bool("ascii", false, "plain ASCII only, for very basic terminals")
		calm        = flag.Bool("calm", false, "turn off idle animations (less CPU and bandwidth)")
		page        = flag.Int("page", 1, "start on page 1-5 (home, procs, net, guard, 24h)")
		fps         = flag.Int("fps", 30, "frames per second while something is animating")
		transparent = flag.Bool("transparent", false, "keep the terminal's own background color")
		noBell      = flag.Bool("no-bell", false, "don't beep on critical alerts")
		snapshot    = flag.String("snapshot", "", "print one frame at WxH (like 120x40) and exit")
		dump        = flag.Bool("dump", false, "print everything larptop collects as JSON and exit")
		demo        = flag.String("demo", "", "fake a problem to see the alarms: battery, hot, full")
		compat      = flag.Bool("compat", false, "let Bubble Tea draw (slower; try it if the screen looks broken)")
		showVersion = flag.Bool("version", false, "print the version")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "larptop %s: a terminal monitor for a home Linux server\n\nusage: larptop [flags]\n\n", version)
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nkeys: 1-5 pages, t theme, z chill, h health, ? help, q quit\n")
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("larptop", version)
		return
	}
	sys.PanicHandler = logPanic
	if *dump {
		runDump()
		return
	}
	cfg := app.LoadConfig()
	st := app.LoadState()
	st.Runs++
	colorFlag := *color
	if colorFlag == "" {
		colorFlag = cfg.Color
	}
	prof, forced, console := detectTerminal(colorFlag)
	opts := app.Options{
		NoIntro: *noIntro, Theme: *theme, Profile: prof, ForcedColor: forced, Console: console && !*ascii,
		ASCII: *ascii, Calm: *calm, Page: *page, FPS: *fps, Transparent: *transparent, NoBell: *noBell, Demo: *demo,
		Compat: *compat,
	}
	if *snapshot != "" {
		runSnapshot(*snapshot, opts, cfg, st)
		return
	}
	if path := os.Getenv("LARPTOP_CPUPROFILE"); path != "" {
		if f, err := os.Create(path); err == nil {
			_ = pprof.StartCPUProfile(f)
			defer pprof.StopCPUProfile()
		}
	}
	m := app.New(opts, cfg, st)
	if opts.Console {
		fmt.Print(ui.ConsolePalette(&m.Theme().Console))
	}
	teaFPS := 15 // we draw ourselves; Bubble Tea only handles the terminal
	if opts.Compat {
		teaFPS = 60
	}
	p := tea.NewProgram(m, tea.WithColorProfile(toColorProfile(prof)), tea.WithFPS(teaFPS))
	ctx, cancel := context.WithCancel(context.Background())
	go sys.NewCollector().Run(ctx, func(v any) { p.Send(v) })
	_, err := p.Run()
	cancel()
	if opts.Console {
		fmt.Print(ui.ConsolePaletteReset)
	}
	_ = st.Save()
	if err != nil {
		pprof.StopCPUProfile()
		fmt.Fprintln(os.Stderr, "larptop:", err)
		os.Exit(1)
	}
}

// detectTerminal works out how many colors we can use. Inside tmux we can
// always send 24-bit color: tmux converts it if the outer terminal can't.
func detectTerminal(flagColor string) (ui.Profile, bool, bool) {
	term := os.Getenv("TERM")
	console := term == "linux"
	switch strings.ToLower(flagColor) {
	case "true", "truecolor", "24bit", "rgb":
		return ui.TrueColor, true, console
	case "256":
		return ui.ANSI256, true, console
	case "16", "ansi":
		return ui.ANSI16, true, console
	}
	if console {
		return ui.ANSI16, false, true
	}
	ct := strings.ToLower(os.Getenv("COLORTERM"))
	switch {
	case ct == "truecolor" || ct == "24bit":
		return ui.TrueColor, false, false
	case os.Getenv("TMUX") != "":
		return ui.TrueColor, false, false
	case os.Getenv("WT_SESSION") != "", os.Getenv("VTE_VERSION") != "", os.Getenv("KONSOLE_VERSION") != "":
		return ui.TrueColor, false, false
	}
	switch os.Getenv("TERM_PROGRAM") {
	case "vscode", "WezTerm", "iTerm.app", "ghostty", "Hyper", "Tabby", "WarpTerminal":
		return ui.TrueColor, false, false
	}
	for _, t := range []string{"kitty", "alacritty", "foot", "direct", "ghostty", "wezterm"} {
		if strings.Contains(term, t) {
			return ui.TrueColor, false, false
		}
	}
	if strings.Contains(term, "256") {
		return ui.ANSI256, false, false
	}
	return ui.ANSI16, false, false
}

func toColorProfile(p ui.Profile) colorprofile.Profile {
	switch p {
	case ui.TrueColor:
		return colorprofile.TrueColor
	case ui.ANSI256:
		return colorprofile.ANSI256
	}
	return colorprofile.ANSI
}

func parseSize(s string) (int, int, bool) {
	a, b, ok := strings.Cut(strings.ToLower(s), "x")
	if !ok {
		return 0, 0, false
	}
	w, e1 := strconv.Atoi(a)
	h, e2 := strconv.Atoi(b)
	return w, h, e1 == nil && e2 == nil && w > 0 && h > 0
}

// runSnapshot collects everything once and prints a single frame.
func runSnapshot(size string, opts app.Options, cfg *app.Config, st *app.State) {
	w, h, ok := parseSize(size)
	if !ok {
		fmt.Fprintln(os.Stderr, "larptop: --snapshot wants WxH, like 120x40")
		os.Exit(2)
	}
	opts.NoIntro = true
	opts.Calm = true
	m := app.New(opts, cfg, st)
	c := sys.NewCollector()
	c.Sample(time.Now())
	for i := 0; i < 4; i++ {
		time.Sleep(300 * time.Millisecond)
		m.Feed(sys.SnapshotMsg{Snapshot: c.Sample(time.Now())})
	}
	now := time.Now()
	s := c.Sample(now)
	m.Feed(sys.SnapshotMsg{Snapshot: s})
	m.Feed(sys.TailscaleMsg{Tailscale: c.Tailscale(now)})
	m.Feed(sys.GuardMsg{Guard: c.Guard(now)})
	m.Feed(sys.HistoryMsg{History: c.History(now, s)})
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	sys.FollowJournal(ctx, 24*time.Hour, func(evs []sys.Event, js sys.JournalStatus) {
		for i := range evs {
			evs[i].Live = false
		}
		m.Feed(sys.EventsMsg{Events: evs, Status: js})
	})
	cancel()
	fmt.Println(m.Snapshot(w, h))
}

func runDump() {
	c := sys.NewCollector()
	c.Sample(time.Now())
	time.Sleep(time.Second)
	now := time.Now()
	s := c.Sample(now)
	out := map[string]any{
		"snapshot":  s,
		"groups":    sys.GroupProcs(s.Procs),
		"tailscale": c.Tailscale(now),
		"guard":     c.Guard(now),
	}
	h := c.History(now, s)
	out["history"] = map[string]any{"points": len(h.Points), "err": h.Err}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}

// logPanic records a crash in a collector so we can find out what broke.
func logPanic(where string, r any) {
	dir := filepath.Join(os.Getenv("HOME"), ".local", "state", "larptop")
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.OpenFile(filepath.Join(dir, "crash.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s panic in %s: %v\n%s\n", time.Now().Format(time.RFC3339), where, r, debug.Stack())
}
