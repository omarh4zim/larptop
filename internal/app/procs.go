package app

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"larptop/internal/sys"
	"larptop/internal/ui"
)

type procView int

const (
	viewList procView = iota
	viewTree
	viewGroups
)

var viewNames = []string{"list", "tree", "apps"}

type sortKey int

const (
	sortCPU sortKey = iota
	sortMem
	sortPID
	sortName
	sortTime
	sortUser
	sortKeyCount
)

var sortNames = []string{"cpu", "mem", "pid", "name", "time", "user"}

type procRow struct {
	p      *sys.Proc
	g      *sys.ProcGroup
	prefix string // tree branches
	child  bool   // member row under an expanded group
}

type procsState struct {
	view       procView
	sort       sortKey
	reverse    bool
	showKernel bool
	filter     string
	typing     bool
	sel        int
	selPID     int
	selGroup   string
	top        int
	expanded   map[string]bool
	rows       []procRow
	visible    int
	procs      []sys.Proc
	groups     []sys.ProcGroup
}

func newProcsState() procsState {
	return procsState{expanded: map[string]bool{}}
}

func (ps *procsState) less(a, b *sys.Proc) bool {
	var r bool
	switch ps.sort {
	case sortCPU:
		if a.CPU != b.CPU {
			r = a.CPU > b.CPU
		} else {
			r = a.RSS > b.RSS
		}
	case sortMem:
		r = a.RSS > b.RSS
	case sortPID:
		r = a.PID < b.PID
	case sortName:
		r = strings.ToLower(a.App) < strings.ToLower(b.App)
	case sortTime:
		r = a.CPUTime > b.CPUTime
	case sortUser:
		if a.User != b.User {
			r = a.User < b.User
		} else {
			r = a.CPU > b.CPU
		}
	}
	if ps.reverse {
		return !r
	}
	return r
}

func (ps *procsState) groupLess(a, b *sys.ProcGroup) bool {
	var r bool
	switch ps.sort {
	case sortCPU:
		if a.CPU != b.CPU {
			r = a.CPU > b.CPU
		} else {
			r = a.RSS > b.RSS
		}
	case sortMem, sortTime:
		r = a.RSS > b.RSS
	case sortPID:
		r = len(a.PIDs) > len(b.PIDs)
	case sortName, sortUser:
		r = strings.ToLower(a.Name) < strings.ToLower(b.Name)
	}
	if ps.reverse {
		return !r
	}
	return r
}

func (ps *procsState) match(p *sys.Proc) bool {
	if p.Kernel && !ps.showKernel {
		return false
	}
	if ps.filter == "" {
		return true
	}
	f := strings.ToLower(ps.filter)
	return strings.Contains(strings.ToLower(p.App), f) || strings.Contains(strings.ToLower(p.Cmd), f) ||
		strings.Contains(strings.ToLower(p.User), f) || strconv.Itoa(p.PID) == f
}

// rebuild recomputes the visible rows from the latest snapshot, keeping
// the selection on the same process.
func (ps *procsState) rebuild(m *Model) {
	ps.procs = m.snap.Procs
	ps.groups = m.groups
	byPID := map[int]*sys.Proc{}
	for i := range ps.procs {
		byPID[ps.procs[i].PID] = &ps.procs[i]
	}
	var rows []procRow
	switch ps.view {
	case viewList:
		var list []*sys.Proc
		for i := range ps.procs {
			if ps.match(&ps.procs[i]) {
				list = append(list, &ps.procs[i])
			}
		}
		sort.SliceStable(list, func(i, j int) bool { return ps.less(list[i], list[j]) })
		for _, p := range list {
			rows = append(rows, procRow{p: p})
		}
	case viewTree:
		kids := map[int][]*sys.Proc{}
		var roots []*sys.Proc
		for i := range ps.procs {
			p := &ps.procs[i]
			if p.Kernel && !ps.showKernel {
				continue
			}
			if _, ok := byPID[p.PPID]; ok && p.PPID != p.PID && !(byPID[p.PPID].Kernel && !ps.showKernel) {
				kids[p.PPID] = append(kids[p.PPID], p)
			} else {
				roots = append(roots, p)
			}
		}
		// With a filter, keep matches and the branches leading to them.
		keep := map[int]bool{}
		if ps.filter != "" {
			for i := range ps.procs {
				p := &ps.procs[i]
				if ps.match(p) {
					for q := p; q != nil; q = byPID[q.PPID] {
						if keep[q.PID] {
							break
						}
						keep[q.PID] = true
						if q.PPID == q.PID {
							break
						}
					}
				}
			}
		}
		var walk func(p *sys.Proc, prefix string, last bool, depth int)
		walk = func(p *sys.Proc, prefix string, last bool, depth int) {
			if ps.filter != "" && !keep[p.PID] {
				return
			}
			branch := ""
			if depth > 0 {
				if last {
					branch = prefix + "└─"
				} else {
					branch = prefix + "├─"
				}
			}
			rows = append(rows, procRow{p: p, prefix: branch})
			ch := kids[p.PID]
			sort.SliceStable(ch, func(i, j int) bool { return ps.less(ch[i], ch[j]) })
			next := prefix
			if depth > 0 {
				if last {
					next += "  "
				} else {
					next += "│ "
				}
			}
			var shown []*sys.Proc
			for _, k := range ch {
				if ps.filter == "" || keep[k.PID] {
					shown = append(shown, k)
				}
			}
			for i, k := range shown {
				if depth < 40 {
					walk(k, next, i == len(shown)-1, depth+1)
				}
			}
		}
		sort.SliceStable(roots, func(i, j int) bool { return roots[i].PID < roots[j].PID })
		for i, r := range roots {
			walk(r, "", i == len(roots)-1, 0)
		}
	case viewGroups:
		var gs []*sys.ProcGroup
		for i := range ps.groups {
			g := &ps.groups[i]
			if g.Kernel && !ps.showKernel {
				continue
			}
			if ps.filter != "" {
				ok := strings.Contains(strings.ToLower(g.Name), strings.ToLower(ps.filter))
				for _, pid := range g.PIDs {
					if p := byPID[pid]; p != nil && ps.match(p) {
						ok = true
					}
				}
				if !ok {
					continue
				}
			}
			gs = append(gs, g)
		}
		sort.SliceStable(gs, func(i, j int) bool { return ps.groupLess(gs[i], gs[j]) })
		for _, g := range gs {
			rows = append(rows, procRow{g: g})
			if ps.expanded[g.Name] {
				var mem []*sys.Proc
				for _, pid := range g.PIDs {
					if p := byPID[pid]; p != nil {
						mem = append(mem, p)
					}
				}
				sort.SliceStable(mem, func(i, j int) bool { return ps.less(mem[i], mem[j]) })
				for i, p := range mem {
					pre := "├─"
					if i == len(mem)-1 {
						pre = "└─"
					}
					rows = append(rows, procRow{p: p, g: g, child: true, prefix: pre})
				}
			}
		}
	}
	ps.rows = rows
	// Keep the selection on the same thing.
	ps.sel = minI(ps.sel, maxI(0, len(rows)-1))
	for i, r := range rows {
		if (r.p != nil && r.p.PID == ps.selPID && ps.selPID != 0) || (r.p == nil && r.g != nil && r.g.Name == ps.selGroup && ps.selGroup != "") {
			ps.sel = i
			break
		}
	}
	ps.remember()
}

func (ps *procsState) remember() {
	if ps.sel < 0 || ps.sel >= len(ps.rows) {
		return
	}
	r := ps.rows[ps.sel]
	if r.p != nil {
		ps.selPID, ps.selGroup = r.p.PID, ""
	} else if r.g != nil {
		ps.selPID, ps.selGroup = 0, r.g.Name
	}
}

func (ps *procsState) move(m *Model, d int) {
	ps.sel = clampInt(ps.sel+d, 0, len(ps.rows)-1)
	ps.remember()
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (ps *procsState) current() *procRow {
	if ps.sel < 0 || ps.sel >= len(ps.rows) {
		return nil
	}
	return &ps.rows[ps.sel]
}

// procsKey handles keys on the procs page. It returns false for keys it
// doesn't use so the global handler can have them.
func (m *Model) procsKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	ps := &m.procs
	key := k.String()
	if ps.typing {
		switch key {
		case "esc":
			ps.filter, ps.typing = "", false
		case "enter":
			ps.typing = false
		case "backspace":
			if r := []rune(ps.filter); len(r) > 0 {
				ps.filter = string(r[:len(r)-1])
			}
		case "ctrl+u":
			ps.filter = ""
		default:
			if t := k.Key().Text; t != "" {
				ps.filter += t
			}
		}
		ps.sel = 0
		ps.rebuild(m)
		return true, nil
	}
	switch key {
	case "up":
		ps.move(m, -1)
	case "down":
		ps.move(m, 1)
	case "pgup", "ctrl+b":
		ps.move(m, -maxI(1, ps.visible-1))
	case "pgdown", "ctrl+f", "space":
		ps.move(m, maxI(1, ps.visible-1))
	case "home", "g":
		ps.move(m, -len(ps.rows))
	case "end", "G":
		ps.move(m, len(ps.rows))
	case "/", "f3", "f4":
		ps.typing = true
	case "esc":
		if ps.filter == "" {
			return false, nil
		}
		ps.filter = ""
	case "s", "f6":
		ps.sort = (ps.sort + 1) % sortKeyCount
		ps.reverse = false
	case "P":
		ps.sort, ps.reverse = sortCPU, false
	case "M":
		ps.sort, ps.reverse = sortMem, false
	case "T":
		ps.sort, ps.reverse = sortTime, false
	case "N":
		ps.sort, ps.reverse = sortPID, false
	case "I", "r":
		ps.reverse = !ps.reverse
	case "v", "f5":
		ps.view = (ps.view + 1) % 3
		ps.top = 0
	case "K":
		ps.showKernel = !ps.showKernel
	case "enter", "right", "left":
		if r := ps.current(); r != nil && r.g != nil && r.p == nil {
			ps.expanded[r.g.Name] = !ps.expanded[r.g.Name]
		} else if key != "enter" {
			return false, nil
		}
	case "k", "f9", "delete":
		m.askKill()
	default:
		return false, nil
	}
	ps.rebuild(m)
	return true, nil
}

// askKill opens the stop/kill dialog for the selected process or app.
func (m *Model) askKill() {
	r := m.procs.current()
	if r == nil {
		return
	}
	var pids []int
	var name string
	mine := true
	uid := uint32(os.Getuid())
	if r.p != nil {
		pids, name = []int{r.p.PID}, fmt.Sprintf("%s (pid %d)", r.p.App, r.p.PID)
		mine = r.p.UID == uid
	} else if r.g != nil {
		name = fmt.Sprintf("all %s of %s", plural(len(r.g.PIDs), "process", "processes"), r.g.Name)
		for _, pid := range r.g.PIDs {
			for _, p := range m.snap.Procs {
				if p.PID == pid {
					if p.UID != uid {
						mine = false
					}
					if !p.Kernel {
						pids = append(pids, pid)
					}
				}
			}
		}
	}
	if len(pids) == 0 {
		m.flash("nothing to stop there")
		return
	}
	if pids[0] == os.Getpid() {
		m.flash("that's me! press q to quit")
		return
	}
	m.openModal(&killModal{pids: pids, name: name, mine: mine})
}

func signalAll(pids []int, sig syscall.Signal) (ok int, err error) {
	for _, pid := range pids {
		if e := syscall.Kill(pid, sig); e != nil {
			err = e
		} else {
			ok++
		}
	}
	return
}

func (m *Model) drawProcs(c *ui.Canvas, r ui.Rect) {
	if !m.haveSnap {
		return
	}
	ps := &m.procs
	th := m.th
	s := m.snap
	// Summary strip.
	y := r.Y
	x := c.Text(r.X+1, y, "cpu ", th.Dim)
	for i := range s.CPU.Cores {
		v := m.val(fmt.Sprintf("core%d", i))
		lv := clampInt(int(v/100*7.99), 0, 7)
		ch := m.g.Full
		if m.g.Low8 != nil {
			ch = m.g.Low8[lv]
		} else if v < 50 {
			ch = m.g.Shade[clampInt(int(v/100*float64(len(m.g.Shade)-1))+1, 1, len(m.g.Shade)-1)]
		}
		c.Put(x, y, ch, ui.Grad(th.Bar, v/100))
		x++
	}
	cpu := m.val("cpu")
	x = c.TextA(x+1, y, fmt.Sprintf("%3d%%", round(cpu)), m.pctColor(cpu), ui.Bold)
	sum := s.ProcSum
	x = m.segs(c, x+2, y, r.Right(), seg{"mem ", th.Dim, 0}, seg{fmt.Sprintf("%s/%s", fmtU(s.Mem.Used), fmtU(s.Mem.Total)), m.pctColor(s.Mem.UsedPct), 0},
		seg{"  swap ", th.Dim, 0}, seg{fmtU(s.Mem.SwapUsed), th.Text, 0},
		seg{"  load ", th.Dim, 0}, seg{fmt.Sprintf("%.2f", s.CPU.Load[0]), m.loadColor(s.CPU.Load[0]), 0},
		seg{"  tasks ", th.Dim, 0}, seg{fmt.Sprintf("%d", sum.Total-sum.Kernel), th.Text, 0},
		seg{fmt.Sprintf(" (+%d kernel) · %d threads", sum.Kernel, sum.Threads), th.Faint, 0})
	if sum.Zombie > 0 {
		m.segs(c, x+1, y, r.Right(), seg{fmt.Sprintf("%d zombie", sum.Zombie), th.Warn, 0})
	}
	y++
	// Table.
	box := ui.Rect{r.X, y, r.W, r.Bottom() - y}
	dir := "↓"
	if ps.reverse {
		dir = "↑"
	}
	if !m.g.Unicode {
		dir = string(m.g.Down)
		if ps.reverse {
			dir = string(m.g.Up)
		}
	}
	right := fmt.Sprintf("view %s · sort %s %s · %d shown", viewNames[ps.view], sortNames[ps.sort], dir, len(ps.rows))
	title := "PROCESSES"
	if ps.filter != "" || ps.typing {
		title = "PROCESSES · filter: " + ps.filter
		if ps.typing && int(m.t*2)%2 == 0 {
			title += "▌"
		}
	}
	in := m.panel(c, box, title, right, th.Dim, lvOK)
	if in.H < 3 {
		return
	}
	type col struct {
		name string
		w    int
		key  sortKey
		left bool
	}
	wide := in.W >= 100
	var cols []col
	if ps.view == viewGroups {
		cols = []col{{"APP", 0, sortName, true}, {"PROCS", 6, sortPID, false}, {"CPU%", 7, sortCPU, false}}
		if wide {
			cols = append(cols, col{"", 11, sortCPU, true})
		}
		cols = append(cols, col{"MEM", 8, sortMem, false}, col{"MEM%", 6, sortMem, false}, col{"USER", 10, sortUser, true}, col{"THR", 5, sortTime, false})
	} else {
		cols = []col{{"PID", 7, sortPID, false}, {"USER", 9, sortUser, true}, {"CPU%", 6, sortCPU, false}}
		if wide {
			cols = append(cols, col{"", 9, sortCPU, true})
		}
		cols = append(cols, col{"MEM", 7, sortMem, false}, col{"MEM%", 6, sortMem, false})
		if in.W >= 76 {
			cols = append(cols, col{"THR", 5, sortTime, false}, col{"S", 2, sortTime, false})
		}
		cols = append(cols, col{"TIME", 8, sortTime, false}, col{"COMMAND", 0, sortName, true})
	}
	fixed := 0
	for _, cl := range cols {
		fixed += cl.w + 1
	}
	flexW := maxI(8, in.W-fixed)
	// Header row.
	hx := in.X
	for _, cl := range cols {
		w := cl.w
		if w == 0 {
			w = flexW
		}
		fg := th.Dim
		a := ui.Attr(0)
		if cl.key == ps.sort && cl.name != "" {
			fg, a = th.Accent, ui.Bold
		}
		label := cl.name
		if cl.left {
			c.TextMax(hx, in.Y, w, label, fg, a)
		} else {
			c.TextRight(hx+w, in.Y, label, fg, a)
		}
		key := cl.key
		m.addHit(c, ui.Rect{hx, in.Y, w, 1}, func(int, int) tea.Cmd {
			if ps.sort == key {
				ps.reverse = !ps.reverse
			} else {
				ps.sort, ps.reverse = key, false
			}
			ps.rebuild(m)
			return nil
		})
		hx += w + 1
	}
	listY := in.Y + 1
	listH := in.H - 2
	ps.visible = listH
	if ps.sel < ps.top {
		ps.top = ps.sel
	}
	if ps.sel >= ps.top+listH {
		ps.top = ps.sel - listH + 1
	}
	ps.top = clampInt(ps.top, 0, maxI(0, len(ps.rows)-listH))
	for i := 0; i < listH; i++ {
		idx := ps.top + i
		if idx >= len(ps.rows) {
			break
		}
		row := ps.rows[idx]
		yy := listY + i
		selected := idx == ps.sel
		if selected {
			for xx := in.X - 1; xx < in.Right()+1; xx++ {
				c.SetBG(xx, yy, th.Select)
			}
		}
		x := in.X
		cell := func(w int, s string, fg ui.Color, left bool, a ui.Attr) {
			if w == 0 {
				w = flexW
			}
			if selected {
				a |= ui.Bold
			}
			if left {
				c.TextMax(x, yy, w, s, fg, a)
			} else {
				c.TextRight(x+w, yy, s, fg, a)
			}
			x += w + 1
		}
		for _, cl := range cols {
			switch {
			case ps.view == viewGroups && row.p == nil:
				g := row.g
				switch cl.name {
				case "APP":
					mark := "+ "
					if ps.expanded[g.Name] {
						mark = "- "
					}
					if len(g.PIDs) == 1 {
						mark = "  "
					}
					cell(cl.w, mark+g.Name, th.Text, true, 0)
				case "PROCS":
					cell(cl.w, fmt.Sprint(len(g.PIDs)), th.Dim, false, 0)
				case "CPU%":
					cell(cl.w, fmt.Sprintf("%.1f", g.CPU), m.procCPUColor(g.CPU), false, 0)
				case "":
					m.usageBar(c, x, yy, cl.w-1, clampF(g.CPU, 0, 100), th.Bar)
					x += cl.w + 1
				case "MEM":
					cell(cl.w, fmtU(g.RSS), th.Text, false, 0)
				case "MEM%":
					cell(cl.w, fmt.Sprintf("%.1f", g.MemPct), m.pctColor(g.MemPct*2), false, 0)
				case "USER":
					cell(cl.w, g.User, th.Dim, true, 0)
				case "THR":
					cell(cl.w, fmt.Sprint(g.Threads), th.Dim, false, 0)
				}
			case ps.view == viewGroups:
				p := row.p
				switch cl.name {
				case "APP":
					cell(cl.w, row.prefix+fmt.Sprintf("%d %s", p.PID, p.Cmd), th.Dim, true, 0)
				case "PROCS":
					cell(cl.w, "", th.Dim, false, 0)
				case "CPU%":
					cell(cl.w, fmt.Sprintf("%.1f", p.CPU), m.procCPUColor(p.CPU), false, 0)
				case "":
					x += cl.w + 1
				case "MEM":
					cell(cl.w, fmtU(p.RSS), th.Dim, false, 0)
				case "MEM%":
					cell(cl.w, fmt.Sprintf("%.1f", p.MemPct), th.Dim, false, 0)
				case "USER":
					cell(cl.w, p.User, th.Dim, true, 0)
				case "THR":
					cell(cl.w, fmt.Sprint(p.Threads), th.Dim, false, 0)
				}
			default:
				p := row.p
				switch cl.name {
				case "PID":
					cell(cl.w, fmt.Sprint(p.PID), th.Dim, false, 0)
				case "USER":
					uc := th.Dim
					if p.User == m.user {
						uc = th.Accent2
					}
					cell(cl.w, p.User, uc, true, 0)
				case "CPU%":
					cell(cl.w, fmt.Sprintf("%.1f", p.CPU), m.procCPUColor(p.CPU), false, 0)
				case "":
					m.usageBar(c, x, yy, cl.w-1, clampF(p.CPU, 0, 100), th.Bar)
					x += cl.w + 1
				case "MEM":
					cell(cl.w, fmtU(p.RSS), th.Text, false, 0)
				case "MEM%":
					cell(cl.w, fmt.Sprintf("%.1f", p.MemPct), m.pctColor(p.MemPct*2), false, 0)
				case "THR":
					cell(cl.w, fmt.Sprint(p.Threads), th.Dim, false, 0)
				case "S":
					sc := th.Dim
					switch p.State {
					case 'R':
						sc = th.Good
					case 'D':
						sc = th.Warn
					case 'Z':
						sc = th.Crit
					}
					cell(cl.w, string(p.State), sc, false, 0)
				case "TIME":
					cell(cl.w, fmtCPUTime(p.CPUTime), th.Dim, false, 0)
				case "COMMAND":
					m.drawCommand(c, x, yy, flexW, row, selected)
					x += flexW + 1
				}
			}
		}
		rowIdx := idx
		m.addHit(c, ui.Rect{in.X, yy, in.W, 1}, func(int, int) tea.Cmd {
			if ps.sel == rowIdx {
				if r := ps.current(); r != nil && r.p == nil && r.g != nil {
					ps.expanded[r.g.Name] = !ps.expanded[r.g.Name]
					ps.rebuild(m)
				}
				return nil
			}
			ps.sel = rowIdx
			ps.remember()
			return nil
		})
	}
	// Scrollbar.
	if len(ps.rows) > listH && listH > 2 {
		barH := maxI(1, listH*listH/len(ps.rows))
		pos := (listH - barH) * ps.top / maxI(1, len(ps.rows)-listH)
		for i := 0; i < listH; i++ {
			ch, col := m.g.V, th.Faint
			if i >= pos && i < pos+barH {
				ch, col = m.g.Full, th.Accent2
			}
			c.Put(in.Right()+1, listY+i, ch, col)
		}
	}
	// Status line with the selected command and keys.
	sy := in.Bottom() - 1
	help := "↑↓ move  / filter  s sort  v view  k kill  K kernel"
	if r := ps.current(); r != nil {
		var info string
		if r.p != nil {
			info = fmt.Sprintf("%d %s · started %s · nice %d · %s", r.p.PID, r.p.Cmd, fmtWhen(r.p.Start, m.now, m.loc), r.p.Nice, r.p.User)
		} else if r.g != nil {
			info = fmt.Sprintf("%s · %s · %s · enter to expand", r.g.Name, plural(len(r.g.PIDs), "process", "processes"), fmtU(r.g.RSS))
		}
		c.TextMax(in.X, sy, in.W-ui.Width(help)-2, info, th.Accent2, 0)
	}
	c.TextRight(in.Right(), sy, help, th.Faint, 0)
}

func (m *Model) procCPUColor(v float64) ui.Color {
	switch {
	case v >= 80:
		return m.th.Crit
	case v >= 30:
		return m.th.Warn
	case v >= 1:
		return m.th.Text
	}
	return m.th.Dim
}

// drawCommand shows the app name bright and the rest of the command dim.
func (m *Model) drawCommand(c *ui.Canvas, x, y, w int, row procRow, selected bool) {
	p := row.p
	a := ui.Attr(0)
	if selected {
		a = ui.Bold
	}
	if row.prefix != "" {
		x = c.TextA(x, y, row.prefix, m.th.Faint, 0)
		w -= ui.Width(row.prefix)
	}
	if w <= 0 {
		return
	}
	name := p.App
	col := m.th.Text
	if p.Kernel {
		col = m.th.Faint
	} else if p.User == m.user {
		col = m.th.Accent
	}
	end := c.TextMax(x, y, w, name, col, a|ui.Bold)
	rest := p.Cmd
	if rest == "" || end >= x+w {
		return
	}
	c.TextMax(end+1, y, x+w-end-1, rest, m.th.Dim, a)
}
