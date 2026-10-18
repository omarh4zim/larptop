package sys

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Proc struct {
	PID, PPID int
	UID       uint32
	User      string
	Comm      string // kernel's 15-char name
	App       string // what we call it: the script/package for interpreters
	Cmd       string // full command line
	State     byte   // R S D Z T I
	Threads   int
	Nice      int
	CPU       float64 // % of one core, like htop
	RSS       uint64
	MemPct    float64
	CPUTime   time.Duration
	Start     time.Time
	Kernel    bool
}

type ProcSummary struct {
	Total, Running, Sleeping, Blocked, Zombie, Threads, Kernel int
}

type procPrev struct{ ticks, start uint64 }

type procInfo struct {
	start  uint64
	cmd    string
	app    string
	uid    uint32
	kernel bool
}

type procReader struct {
	prev    map[int]procPrev
	prevT   time.Time
	info    map[int]procInfo
	users   map[uint32]string
	usersAt time.Time
	btime   int64
	page    uint64
}

const pfKthread = 0x00200000

func (r *procReader) loadUsers(now time.Time) {
	if r.users != nil && now.Sub(r.usersAt) < time.Minute {
		return
	}
	r.usersAt = now
	r.users = map[uint32]string{}
	for _, line := range strings.Split(readFile("/etc/passwd"), "\n") {
		f := strings.Split(line, ":")
		if len(f) > 2 {
			if id, err := strconv.ParseUint(f[2], 10, 32); err == nil {
				r.users[uint32(id)] = f[0]
			}
		}
	}
}

func (r *procReader) userName(uid uint32) string {
	if n, ok := r.users[uid]; ok {
		return n
	}
	return strconv.Itoa(int(uid))
}

func (r *procReader) read(now time.Time, memTotal uint64) ([]Proc, ProcSummary) {
	if r.prev == nil {
		r.prev = map[int]procPrev{}
		r.info = map[int]procInfo{}
		r.page = uint64(os.Getpagesize())
		for _, line := range strings.Split(readFile("/proc/stat"), "\n") {
			if strings.HasPrefix(line, "btime ") {
				r.btime = int64(atou(line[6:]))
			}
		}
	}
	r.loadUsers(now)
	dt := now.Sub(r.prevT).Seconds()
	entries, _ := os.ReadDir("/proc")
	procs := make([]Proc, 0, len(entries))
	cur := make(map[int]procPrev, len(entries))
	var sum ProcSummary
	for _, e := range entries {
		name := e.Name()
		if name[0] < '0' || name[0] > '9' {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		stat := readFile("/proc/" + name + "/stat")
		i, j := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
		if i < 0 || j < i || j+2 > len(stat) {
			continue
		}
		rest := fields(stat[j+2:])
		if len(rest) < 22 {
			continue
		}
		p := Proc{PID: pid, Comm: stat[i+1 : j], State: rest[0][0]}
		p.PPID = atoi(rest[1])
		flags := atou(rest[6])
		ticks := atou(rest[11]) + atou(rest[12])
		p.Nice = atoi(rest[16])
		p.Threads = atoi(rest[17])
		start := atou(rest[19])
		p.RSS = atou(rest[21]) * r.page
		p.Kernel = flags&pfKthread != 0 || pid == 2 || p.PPID == 2
		p.CPUTime = time.Duration(ticks) * time.Second / clkTck
		p.Start = time.Unix(r.btime+int64(start/clkTck), 0)
		if pv, ok := r.prev[pid]; ok && pv.start == start && dt > 0 && ticks >= pv.ticks {
			p.CPU = float64(ticks-pv.ticks) / clkTck / dt * 100
		}
		cur[pid] = procPrev{ticks, start}

		inf, ok := r.info[pid]
		if !ok || inf.start != start {
			inf = procInfo{start: start, kernel: p.Kernel}
			if fi, err := os.Stat("/proc/" + name); err == nil {
				if st, ok := fi.Sys().(*syscall.Stat_t); ok {
					inf.uid = st.Uid
				}
			}
			argv := strings.Split(strings.TrimRight(readFile("/proc/"+name+"/cmdline"), "\x00"), "\x00")
			if len(argv) == 1 && argv[0] == "" {
				argv = nil
			}
			inf.cmd = strings.Join(argv, " ")
			if p.Kernel || len(argv) == 0 || pid == 1 {
				inf.app = p.Comm
			} else {
				inf.app = AppName(p.Comm, argv)
			}
			r.info[pid] = inf
		}
		p.UID, p.Cmd, p.App = inf.uid, inf.cmd, inf.app
		p.User = r.userName(p.UID)
		if p.Cmd == "" {
			p.Cmd = "[" + p.Comm + "]"
		}
		if memTotal > 0 {
			p.MemPct = 100 * float64(p.RSS) / float64(memTotal)
		}
		sum.Total++
		sum.Threads += p.Threads
		if p.Kernel {
			sum.Kernel++
		}
		switch p.State {
		case 'R':
			sum.Running++
		case 'D':
			sum.Blocked++
		case 'Z':
			sum.Zombie++
		default:
			sum.Sleeping++
		}
		procs = append(procs, p)
	}
	for pid := range r.info {
		if _, ok := cur[pid]; !ok {
			delete(r.info, pid)
		}
	}
	r.prev, r.prevT = cur, now
	return procs, sum
}

var shells = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "fish": true}

var interpreters = map[string]bool{
	"node": true, "nodejs": true, "bun": true, "deno": true, "ruby": true, "perl": true,
	"php": true, "java": true, "python": true, "python2": true, "python3": true, "pypy3": true,
	"MainThread": true, "tsx": true, "ts-node": true,
}

var runners = map[string]bool{"npm": true, "npx": true, "pnpm": true, "yarn": true, "bunx": true, "uvx": true, "pipx": true}

var runnerVerbs = map[string]bool{"exec": true, "x": true, "run": true, "run-script": true, "start": true, "dlx": true}

var genericNames = map[string]bool{
	"index": true, "main": true, "cli": true, "server": true, "app": true, "run": true,
	"start": true, "__main__": true, "bin": true, "entry": true, "mod": true,
}

var skipDirs = map[string]bool{
	"bin": true, ".bin": true, "dist": true, "lib": true, "src": true, "build": true,
	"out": true, "node_modules": true, "cli": true, "scripts": true,
}

func isInterp(name string) bool {
	return interpreters[name] || strings.HasPrefix(name, "python3.") || strings.HasPrefix(name, "python2.")
}

// scriptName names a script path: /x/foo/bin/index.js -> foo, /x/bar.py -> bar.
func scriptName(path string) string {
	path = strings.Trim(path, `'"`)
	base := filepath.Base(path)
	for _, ext := range []string{".js", ".mjs", ".cjs", ".ts", ".mts", ".py", ".rb", ".pl", ".php", ".jar", ".sh"} {
		base = strings.TrimSuffix(base, ext)
	}
	if !genericNames[base] {
		return base
	}
	dir := filepath.Dir(path)
	for dir != "/" && dir != "." && skipDirs[filepath.Base(dir)] {
		dir = filepath.Dir(dir)
	}
	if d := filepath.Base(dir); d != "/" && d != "." {
		return d
	}
	return base
}

// pkgName cleans a package spec: @scope/name@1.2.3 -> name.
func pkgName(s string) string {
	s = strings.Trim(s, `'"`)
	if i := strings.LastIndexByte(s, '@'); i > 0 {
		s = s[:i]
	}
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// AppName gives a process a human name. Interpreters are named after the
// script they run, package runners after the package, and `sh -c` wrappers
// after the command they wrap.
func AppName(comm string, argv []string) string {
	if len(argv) == 1 && strings.ContainsRune(argv[0], ' ') && !exists(argv[0]) {
		argv = fields(argv[0]) // the process rewrote its title (npm, sshd, tmux)
	}
	if len(argv) == 0 {
		return comm
	}
	base := strings.TrimSuffix(strings.TrimLeft(filepath.Base(argv[0]), "-"), ":")
	name := base
	switch {
	case shells[base] && len(argv) > 2 && argv[1] == "-c":
		words := fields(strings.TrimPrefix(strings.TrimSpace(argv[2]), "exec "))
		if len(words) > 0 {
			w := strings.Trim(words[0], `'"`)
			return AppName(filepath.Base(w), append([]string{w}, words[1:]...))
		}
	case isInterp(base) || isInterp(comm):
		name = base
		for i := 1; i < len(argv); i++ {
			a := argv[i]
			if a == "-m" && i+1 < len(argv) && strings.HasPrefix(base, "python") {
				return strings.Split(argv[i+1], ".")[0]
			}
			if a == "-jar" && i+1 < len(argv) {
				return scriptName(argv[i+1])
			}
			if a == "-c" || a == "-e" || a == "--eval" {
				break
			}
			if strings.HasPrefix(a, "-") {
				continue
			}
			if base == "java" {
				parts := strings.Split(a, ".")
				return parts[len(parts)-1]
			}
			return scriptName(a)
		}
	case runners[base]:
		for _, a := range argv[1:] {
			if runnerVerbs[a] || strings.HasPrefix(a, "-") {
				continue
			}
			return pkgName(a)
		}
	}
	if name == "" {
		name = comm
	}
	if len(name) > 24 {
		name = name[:24]
	}
	return name
}

type ProcGroup struct {
	Name    string
	PIDs    []int
	CPU     float64
	RSS     uint64
	MemPct  float64
	User    string
	Kernel  bool
	Threads int
}

func namesMatch(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	return a == b || prefixSep(a, b) || prefixSep(b, a)
}

func prefixSep(x, y string) bool {
	return len(x) > len(y) && strings.HasPrefix(x, y) && strings.ContainsRune("-_.:@", rune(x[len(y)]))
}

// GroupProcs folds helper processes into the app that started them (a child
// joins its parent when their names match, like rea-agents -> sh 'rea' ->
// node rea), then merges groups that share a name (four claude sessions
// become one "claude x4"). Kernel threads become one group.
func GroupProcs(ps []Proc) []ProcGroup {
	byPID := make(map[int]*Proc, len(ps))
	for i := range ps {
		byPID[ps[i].PID] = &ps[i]
	}
	root := make(map[int]int, len(ps))
	var find func(p *Proc, depth int) int
	find = func(p *Proc, depth int) int {
		if r, ok := root[p.PID]; ok {
			return r
		}
		r := p.PID
		if par, ok := byPID[p.PPID]; ok && depth < 64 && par.PID != 1 && !par.Kernel && namesMatch(p.App, par.App) {
			r = find(par, depth+1)
		}
		root[p.PID] = r
		return r
	}
	idx := map[string]int{}
	var groups []ProcGroup
	for i := range ps {
		p := &ps[i]
		name := "kernel"
		if !p.Kernel {
			name = byPID[find(p, 0)].App
		}
		gi, ok := idx[name]
		if !ok {
			gi = len(groups)
			idx[name] = gi
			groups = append(groups, ProcGroup{Name: name, User: p.User, Kernel: p.Kernel})
		}
		g := &groups[gi]
		g.PIDs = append(g.PIDs, p.PID)
		g.CPU += p.CPU
		g.RSS += p.RSS
		g.MemPct += p.MemPct
		g.Threads += p.Threads
		if g.User != p.User {
			g.User = "*"
		}
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].RSS > groups[j].RSS })
	return groups
}
