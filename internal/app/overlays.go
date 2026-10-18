package app

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"larptop/internal/ui"
)

type modal interface {
	draw(m *Model, c *ui.Canvas)
	key(m *Model, k tea.KeyPressMsg) (close bool, cmd tea.Cmd)
	openedAt() float64
	setOpened(t float64)
}

type scroller interface{ scroll(d int) }

type modalBase struct{ at float64 }

func (b *modalBase) openedAt() float64   { return b.at }
func (b *modalBase) setOpened(t float64) { b.at = t }

func (m *Model) openModal(md modal) {
	md.setOpened(m.t)
	m.modal = md
}

func (m *Model) modalOpened() float64 {
	if m.modal == nil {
		return -10
	}
	return m.modal.openedAt()
}

// modalBox dims the screen and draws a centered box that pops open.
func (m *Model) modalBox(c *ui.Canvas, w, h int, title string, border ui.Color) ui.Rect {
	w, h = minI(w, c.W-2), minI(h, c.H-2)
	age := m.t - m.modalOpened()
	scale := 1.0
	if age < 0.22 && !m.calm {
		scale = 0.6 + 0.4*ui.EaseOutBack(age/0.22)
	}
	bw, bh := maxI(4, int(float64(w)*scale)), maxI(3, int(float64(h)*scale))
	for i := range c.Cells {
		cell := &c.Cells[i]
		cell.FG = ui.Lerp(cell.FG, m.th.BG, 0.65)
		if cell.BG.Set() && cell.BG != m.th.BG {
			cell.BG = ui.Lerp(cell.BG, m.th.BG, 0.65)
		}
	}
	r := ui.Rect{(c.W - bw) / 2, (c.H - bh) / 2, bw, bh}
	fill := ui.Lerp(m.th.BG, m.th.Border, 0.18)
	if m.opts.Profile == ui.ANSI16 {
		fill = m.th.BG
	}
	c.Fill(r, ' ', m.th.Text, fill)
	in := ui.Box(c, r, m.g, ui.BoxStyle{Title: title, Border: border, TitleFG: m.th.Title})
	m.addHit(c, r, func(int, int) tea.Cmd { return nil })
	return ui.Rect{in.X + 1, in.Y, in.W - 2, in.H}
}

// Help.

type helpModal struct{ modalBase }

func (h *helpModal) key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) { return true, nil }

func (h *helpModal) draw(m *Model, c *ui.Canvas) {
	th := m.th
	in := m.modalBox(c, 92, 26, "larptop · keys", th.Accent)
	left := [][2]string{
		{"1-5  tab", "switch page"}, {"←  →", "previous / next page"}, {"t  T", "next / previous theme"},
		{"z", "chill mode / screensaver"}, {"a", "animations on / off"}, {"h", "health report"},
		{"u", "install updates"}, {"x", "dismiss popups"}, {"?", "this help"}, {"q", "quit"},
	}
	right := [][2]string{
		{"↑ ↓  pgup pgdn", "move"}, {"/", "filter (esc clears)"}, {"s", "change sort"}, {"P M T N", "sort by cpu, mem, time, pid"},
		{"I", "reverse sort"}, {"v", "list / tree / apps view"}, {"enter", "expand an app"},
		{"k", "stop or kill the selection"}, {"K", "show kernel threads"},
	}
	y := in.Y
	c.TextA(in.X, y, "EVERYWHERE", th.Title, ui.Bold)
	c.TextA(in.X+44, y, "PROCS PAGE", th.Title, ui.Bold)
	y++
	for i := 0; i < maxI(len(left), len(right)); i++ {
		if i < len(left) {
			x := c.TextA(in.X, y+i, fmt.Sprintf("%-10s", left[i][0]), th.Accent, ui.Bold)
			c.TextMax(x+1, y+i, 31, left[i][1], th.Text, 0)
		}
		if i < len(right) {
			x := c.TextA(in.X+44, y+i, fmt.Sprintf("%-15s", right[i][0]), th.Accent, ui.Bold)
			c.TextMax(x+1, y+i, in.Right()-x-1, right[i][1], th.Text, 0)
		}
	}
	y += maxI(len(left), len(right)) + 1
	m.segs(c, in.X, y, in.Right(), seg{"GUARD PAGE  ", th.Title, ui.Bold}, seg{"p ", th.Accent, ui.Bold}, seg{"mark new open ports as expected   ", th.Text, 0},
		seg{"f ", th.Accent, ui.Bold}, seg{"restart failed services", th.Text, 0})
	y++
	m.segs(c, in.X, y, in.Right(), seg{"24H PAGE    ", th.Title, ui.Bold}, seg{"← → ", th.Accent, ui.Bold}, seg{"move the time cursor (or click a chart), ", th.Text, 0},
		seg{"esc ", th.Accent, ui.Bold}, seg{"hide it", th.Text, 0})
	y += 2
	c.TextA(in.X, y, "COLORS", th.Title, ui.Bold)
	x := c.Text(in.X+12, y, "good", th.Good)
	x = c.Text(x+2, y, "heads up", th.Warn)
	x = c.Text(x+2, y, "bad", th.Crit)
	c.Text(x+2, y, "info", th.Accent)
	y++
	ui.HBar(c, in.X+12, y, 30, 1, m.g, m.gradFn(th.Bar), th.Track, th.Faint)
	c.Text(in.X+44, y, "bars change color as they fill", th.Dim)
	y += 2
	var names []string
	for _, t := range ui.Themes {
		if t == th {
			names = append(names, "["+t.Name+"]")
		} else {
			names = append(names, t.Name)
		}
	}
	m.segs(c, in.X, y, in.Right(), seg{"themes ", th.Dim, 0}, seg{strings.Join(names, "  "), th.Text, 0})
	y++
	m.segs(c, in.X, y, in.Right(), seg{"config ", th.Dim, 0}, seg{"~/.config/larptop/config.json", th.Text, 0}, seg{"  ·  colors ", th.Dim, 0}, seg{m.rend.Profile.String(), th.Text, 0})
	c.TextRight(in.Right(), in.Bottom()-1, "any key closes", th.Faint, 0)
}

// Health report.

type healthModal struct {
	modalBase
	off int
}

func (h *healthModal) scroll(d int) { h.off = maxI(0, h.off+d) }

func (h *healthModal) key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "down", "j":
		h.scroll(1)
		return false, nil
	case "up":
		h.scroll(-1)
		return false, nil
	case "u":
		_, cmd := m.fixKey("u")
		return false, cmd
	}
	return true, nil
}

func (h *healthModal) draw(m *Model, c *ui.Canvas) {
	th := m.th
	hl := m.health
	col := m.healthColor(float64(hl.Score))
	in := m.modalBox(c, 96, 30, "health report", col)
	y := in.Y
	big, ok := ui.BlockText(fmt.Sprint(hl.Score), 1)
	if ok && in.H > 14 {
		big.Draw(c, in.X, y, func(cx, cy int) ui.Color { return ui.Lerp(col, col.Scale(1.4), float64(cy)/5) })
		gx := in.X + big.W + 3
		c.TextA(gx, y+1, "grade "+hl.Grade, col, ui.Bold)
		c.Text(gx, y+2, fmt.Sprintf("%d issue(s) · %d checks", hl.Issues, len(hl.Checks)), th.Dim)
		c.Text(gx, y+3, "every failed check costs points;", th.Faint)
		c.Text(gx, y+4, "fix them from the top down", th.Faint)
		y += 6
	} else {
		c.TextA(in.X, y, fmt.Sprintf("score %d · grade %s", hl.Score, hl.Grade), col, ui.Bold)
		y += 2
	}
	var lines [][]seg
	// Problems first, then the passing checks.
	for pass := 0; pass < 2; pass++ {
		for _, ch := range hl.Checks {
			bad := ch.Lv >= lvInfo && ch.Penalty > 0
			if (pass == 0) != bad {
				continue
			}
			icon, ic := string(m.g.Check), th.Good
			switch ch.Lv {
			case lvCrit:
				icon, ic = "!!", th.Crit
			case lvWarn:
				icon, ic = string(m.g.Warn), th.Warn
			case lvInfo:
				if bad {
					icon, ic = "i", th.Accent
				}
			}
			pen := ""
			if ch.Penalty > 0 {
				pen = fmt.Sprintf("-%d", ch.Penalty)
			}
			lines = append(lines, []seg{{fmt.Sprintf("%-3s", icon), ic, ui.Bold}, {fmt.Sprintf("%-4s", pen), th.Crit, 0},
				{fmt.Sprintf("%-17s", ch.Name), th.Text, ui.Bold}, {ch.Detail, th.Dim, 0}})
			if bad && ch.Fix != "" {
				lines = append(lines, []seg{{"       " + string(m.g.Right) + " ", th.Accent, 0}, {ch.Fix, th.Accent2, 0}})
			}
		}
		if pass == 0 && len(lines) > 0 {
			lines = append(lines, nil)
		}
	}
	room := in.Bottom() - 1 - y
	h.off = clampInt(h.off, 0, maxI(0, len(lines)-room))
	for i := h.off; i < len(lines) && y < in.Bottom()-1; i++ {
		m.segs(c, in.X, y, in.Right(), lines[i]...)
		y++
	}
	c.TextRight(in.Right(), in.Bottom()-1, "↑↓ scroll · u install updates · any key closes", th.Faint, 0)
}

// Kill.

type killModal struct {
	modalBase
	pids []int
	name string
	mine bool
}

func (k *killModal) key(m *Model, msg tea.KeyPressMsg) (bool, tea.Cmd) {
	switch msg.String() {
	case "t", "enter", "y":
		if !k.mine {
			return false, nil
		}
		n, err := signalAll(k.pids, syscall.SIGTERM)
		m.reportKill(n, err, "asked to stop")
	case "9":
		if !k.mine {
			return false, nil
		}
		n, err := signalAll(k.pids, syscall.SIGKILL)
		m.reportKill(n, err, "killed")
	case "s":
		if k.mine {
			return false, nil
		}
		var ids []string
		for _, p := range k.pids {
			ids = append(ids, fmt.Sprint(p))
		}
		return true, m.runHere("sudo kill -TERM " + strings.Join(ids, " "))
	}
	return true, nil
}

func (m *Model) reportKill(n int, err error, verb string) {
	switch {
	case err != nil && n == 0:
		m.flash("couldn't: " + err.Error())
	default:
		m.flash(fmt.Sprintf("%s %s", verb, plural(n, "process", "processes")))
	}
}

func (k *killModal) draw(m *Model, c *ui.Canvas) {
	th := m.th
	in := m.modalBox(c, 64, 9, "stop a process", th.Warn)
	c.TextMax(in.X, in.Y, in.W, "Stop "+k.name+"?", th.Text, ui.Bold)
	y := in.Y + 2
	if k.mine {
		m.segs(c, in.X, y, in.Right(), seg{"t / enter ", th.Accent, ui.Bold}, seg{"ask it to stop (SIGTERM, lets it clean up)", th.Text, 0})
		m.segs(c, in.X, y+1, in.Right(), seg{"9         ", th.Crit, ui.Bold}, seg{"kill it now (SIGKILL)", th.Text, 0})
	} else {
		c.TextMax(in.X, y, in.W, "It isn't yours, so this needs sudo.", th.Warn, 0)
		m.segs(c, in.X, y+1, in.Right(), seg{"s ", th.Accent, ui.Bold}, seg{"run sudo kill (asks for your password)", th.Text, 0})
	}
	c.Text(in.X, y+3, "esc cancels", th.Faint)
}

// Run a command (sudo) in the terminal.

type runModal struct {
	modalBase
	title string
	lines []string
	cmd   string
}

func newRunModal(title string, lines []string, cmd string) *runModal {
	return &runModal{title: title, lines: lines, cmd: cmd}
}

func (r *runModal) key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "enter", "y":
		return true, m.runHere(r.cmd)
	case "w":
		if os.Getenv("TMUX") != "" {
			m.runInTmux(r.cmd)
			return true, nil
		}
		return false, nil
	}
	return true, nil
}

func (r *runModal) draw(m *Model, c *ui.Canvas) {
	th := m.th
	in := m.modalBox(c, 70, 9+len(r.lines), r.title, th.Accent)
	y := in.Y
	for _, l := range r.lines {
		c.TextMax(in.X, y, in.W, l, th.Text, 0)
		y++
	}
	y++
	c.TextMax(in.X, y, in.W, "$ "+r.cmd, th.Accent2, ui.Bold)
	y += 2
	m.segs(c, in.X, y, in.Right(), seg{"enter ", th.Accent, ui.Bold}, seg{"run it here", th.Text, 0})
	if os.Getenv("TMUX") != "" {
		m.segs(c, in.X+24, y, in.Right(), seg{"w ", th.Accent, ui.Bold}, seg{"type it in a new tmux window", th.Text, 0})
	}
	c.Text(in.X, y+1, "esc cancels", th.Faint)
}

type execDoneMsg struct{ text string }

// runHere hands the terminal to a shell command, then comes back.
func (m *Model) runHere(cmdline string) tea.Cmd {
	script := cmdline + `; s=$?; echo; if [ $s -eq 0 ]; then echo "done."; else echo "exited with code $s"; fi; read -rp "press enter to go back to larptop " _`
	cmd := exec.Command("bash", "-c", script)
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		if err != nil {
			return execDoneMsg{"couldn't run it: " + err.Error()}
		}
		return execDoneMsg{"back from: " + cmdline}
	})
}

// runInTmux opens a tmux window with the command typed but not run.
func (m *Model) runInTmux(cmdline string) {
	out, err := exec.Command("tmux", "new-window", "-P", "-F", "#{window_id}", "-n", "larptop-fix").Output()
	if err != nil {
		m.flash("tmux: " + err.Error())
		return
	}
	id := strings.TrimSpace(string(out))
	_ = exec.Command("tmux", "send-keys", "-t", id, "-l", cmdline).Run()
	m.flash("typed it in tmux window " + id + ": press enter there")
}
