package sys

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Listener struct {
	Proto string // tcp, udp
	Addr  string // as bound: 0.0.0.0, ::, 127.0.0.1, 100.x...
	Port  int
	Scope string // loopback, tailnet, lan, all, public
	Label string // ssh, tailscale, dns, dhcp...
	UID   uint32
	V6    bool
	Both  bool      // listening on v4 and v6
	Since time.Time // when larptop first saw it
}

// Key identifies a listener for the "new port" check.
func (l Listener) Key() string { return fmt.Sprintf("%s/%d@%s", l.Proto, l.Port, l.Scope) }

// Exposed means something other than this machine can reach it.
func (l Listener) Exposed() bool { return l.Scope != "loopback" }

type Session struct {
	User, TTY, From string
	Since           time.Time
}

type Unit struct {
	Name   string
	Active string // active, inactive, failed, activating
	Sub    string
	Desc   string
}

type Boot struct {
	Index int
	ID    string
	First time.Time
	Last  time.Time
	End   string // why it ended, "" for the current boot
	Clean bool
}

type Updates struct {
	Known          bool
	Total          int
	Security       int
	Checked        time.Time
	RebootRequired bool
	RebootPkgs     []string
}

type Guard struct {
	UFW         string // on, off, missing
	Listeners   []Listener
	Failed      []Unit
	Services    []Unit
	Updates     Updates
	SSHMethods  []string // what sshd accepts: publickey, password, ...
	Sessions    []Session
	Boots       []Boot
	AutoUpgrade struct {
		Last    time.Time
		Summary string
	}
	At time.Time
}

// SSHPassword reports whether sshd still accepts passwords (or keyboard-interactive).
func (g Guard) SSHPassword() (allowed, known bool) {
	if len(g.SSHMethods) == 0 {
		return false, false
	}
	for _, m := range g.SSHMethods {
		if m == "password" || m == "keyboard-interactive" {
			return true, true
		}
	}
	return false, true
}

type guardReader struct {
	last      Guard
	fastAt    time.Time
	slowAt    time.Time
	probeAt   time.Time
	bootsAt   time.Time
	bootEnds  map[string]Boot
	tsNet     *net.IPNet
	tsNet6    *net.IPNet
	cgnat     *net.IPNet
	privNets  []*net.IPNet
	wifiIface string
	ephLo     int // the kernel's range for client ports
	ephHi     int
	seen      map[string]time.Time
}

func (r *guardReader) init() {
	_, r.cgnat, _ = net.ParseCIDR("100.64.0.0/10")
	_, r.tsNet6, _ = net.ParseCIDR("fd7a:115c:a1e0::/48")
	for _, c := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fc00::/7", "fe80::/10"} {
		_, n, _ := net.ParseCIDR(c)
		r.privNets = append(r.privNets, n)
	}
	r.bootEnds = map[string]Boot{}
	r.seen = map[string]time.Time{}
	r.ephLo, r.ephHi = 32768, 60999
	if f := fields(readFile("/proc/sys/net/ipv4/ip_local_port_range")); len(f) == 2 {
		r.ephLo, r.ephHi = atoi(f[0]), atoi(f[1])
	}
}

func (r *guardReader) scope(ip net.IP) string {
	switch {
	case ip.IsLoopback():
		return "loopback"
	case ip.IsUnspecified():
		return "all"
	case r.cgnat.Contains(ip) || r.tsNet6.Contains(ip):
		return "tailnet"
	}
	for _, n := range r.privNets {
		if n.Contains(ip) {
			return "lan"
		}
	}
	return "public"
}

var portLabels = map[string]string{
	"tcp/22": "ssh", "udp/41641": "tailscale", "tcp/53": "dns", "udp/53": "dns", "udp/68": "dhcp",
	"udp/67": "dhcp", "udp/5353": "mdns", "udp/123": "ntp", "udp/323": "chrony", "tcp/631": "printing",
	"tcp/80": "http", "tcp/443": "https", "udp/443": "http3", "tcp/3000": "dev server", "tcp/5173": "vite",
	"tcp/8080": "http-alt", "tcp/8000": "http-alt", "tcp/5432": "postgres", "tcp/3306": "mysql",
	"tcp/6379": "redis", "tcp/27017": "mongodb", "tcp/9090": "prometheus", "tcp/1883": "mqtt",
	"tcp/445": "smb", "tcp/139": "smb", "tcp/2049": "nfs", "tcp/9100": "node-exporter", "udp/1900": "ssdp",
}

func parseHexAddr(s string) (net.IP, int) {
	i := strings.IndexByte(s, ':')
	if i < 0 {
		return nil, 0
	}
	b, err := hex.DecodeString(s[:i])
	if err != nil {
		return nil, 0
	}
	port, _ := strconv.ParseUint(s[i+1:], 16, 16)
	// The kernel prints each 32-bit word in host (little-endian) order.
	for w := 0; w+4 <= len(b); w += 4 {
		b[w], b[w+1], b[w+2], b[w+3] = b[w+3], b[w+2], b[w+1], b[w]
	}
	return net.IP(b), int(port)
}

func (r *guardReader) listeners(now time.Time) []Listener {
	type src struct {
		path, proto string
		v6          bool
	}
	var out []Listener
	seen := map[string]int{}
	for _, s := range []src{{"/proc/net/tcp", "tcp", false}, {"/proc/net/tcp6", "tcp", true}, {"/proc/net/udp", "udp", false}, {"/proc/net/udp6", "udp", true}} {
		lines := strings.Split(readFile(s.path), "\n")
		if len(lines) < 2 {
			continue
		}
		for _, line := range lines[1:] {
			f := fields(line)
			if len(f) < 10 {
				continue
			}
			st := f[3]
			if (s.proto == "tcp" && st != "0A") || (s.proto == "udp" && st != "07") {
				continue
			}
			if s.proto == "udp" && !strings.HasSuffix(f[2], ":0000") {
				continue // connected UDP socket, not a listener
			}
			ip, port := parseHexAddr(f[1])
			if ip == nil {
				continue
			}
			if v4 := ip.To4(); v4 != nil && s.v6 && !ip.IsUnspecified() {
				ip = v4 // v4-mapped
			}
			l := Listener{Proto: s.proto, Port: port, V6: s.v6, UID: uint32(atou(f[7]))}
			l.Scope = r.scope(ip)
			if ip.IsUnspecified() {
				l.Addr = "*"
			} else {
				l.Addr = ip.String()
			}
			l.Label = portLabels[fmt.Sprintf("%s/%d", s.proto, port)]
			if l.Label == "" && l.Scope == "tailnet" && l.UID == 0 {
				l.Label = "tailscale peerapi"
			}
			// An unconnected UDP socket on a random high port is almost
			// always a client (DNS lookups, apt...), not a service.
			if s.proto == "udp" && l.Label == "" && port >= r.ephLo && port <= r.ephHi {
				continue
			}
			key := fmt.Sprintf("%s/%d/%s/%s", l.Proto, l.Port, l.Scope, strings.TrimPrefix(l.Addr, "::ffff:"))
			if l.Addr == "*" {
				key = fmt.Sprintf("%s/%d/all", l.Proto, l.Port)
			}
			if i, ok := seen[key]; ok {
				if out[i].V6 != l.V6 {
					out[i].Both = true
				}
				continue
			}
			seen[key] = len(out)
			out = append(out, l)
		}
	}
	alive := map[string]bool{}
	for i := range out {
		k := out[i].Key() + "@" + out[i].Addr
		alive[k] = true
		if _, ok := r.seen[k]; !ok {
			r.seen[k] = now
		}
		out[i].Since = r.seen[k]
	}
	for k := range r.seen {
		if !alive[k] {
			delete(r.seen, k)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Exposed() != b.Exposed() {
			return a.Exposed()
		}
		if a.Port != b.Port {
			return a.Port < b.Port
		}
		return a.Proto < b.Proto
	})
	return out
}

// sessions reads utmp directly; `who` output depends on the locale.
func sessions() []Session {
	b, err := os.ReadFile("/var/run/utmp")
	if err != nil {
		return nil
	}
	const recSize, userProcess = 384, 7
	cstr := func(x []byte) string {
		if i := bytes.IndexByte(x, 0); i >= 0 {
			x = x[:i]
		}
		return string(x)
	}
	var ss []Session
	for off := 0; off+recSize <= len(b); off += recSize {
		r := b[off : off+recSize]
		if binary.LittleEndian.Uint16(r[0:2]) != userProcess {
			continue
		}
		pid := binary.LittleEndian.Uint32(r[4:8])
		if !exists("/proc/" + strconv.Itoa(int(pid))) {
			continue // stale entry
		}
		sec := int64(int32(binary.LittleEndian.Uint32(r[340:344])))
		ss = append(ss, Session{
			TTY:   cstr(r[8:40]),
			User:  cstr(r[44:76]),
			From:  cstr(r[76:332]),
			Since: time.Unix(sec, 0),
		})
	}
	return ss
}

type unitJSON struct {
	Unit, Load, Active, Sub, Description string
}

func failedUnits() []Unit {
	out, err := run(4*time.Second, "systemctl", "list-units", "--failed", "--output=json", "--no-pager", "--plain")
	if err != nil {
		return nil
	}
	var us []unitJSON
	_ = json.Unmarshal([]byte(out), &us)
	var res []Unit
	for _, u := range us {
		res = append(res, Unit{Name: u.Unit, Active: u.Active, Sub: u.Sub, Desc: u.Description})
	}
	return res
}

// keyServices are the units worth a green dot. Missing ones are skipped.
func (r *guardReader) keyServices() []Unit {
	names := []string{"ssh.socket", "tailscaled.service", "ufw.service", "systemd-networkd.service"}
	if r.wifiIface != "" {
		names = append(names, "netplan-wpa-"+r.wifiIface+".service")
	}
	names = append(names, "systemd-resolved.service", "systemd-timesyncd.service", "cron.service",
		"sysstat-collect.timer", "smartmontools.service", "unattended-upgrades.service", "thermald.service")
	args := append([]string{"show", "-p", "Id", "-p", "LoadState", "-p", "ActiveState", "-p", "SubState", "--no-pager"}, names...)
	out, err := run(4*time.Second, "systemctl", args...)
	if err != nil {
		return nil
	}
	var res []Unit
	for _, block := range strings.Split(out, "\n\n") {
		kv := map[string]string{}
		for _, line := range strings.Split(block, "\n") {
			if i := strings.IndexByte(line, '='); i > 0 {
				kv[line[:i]] = line[i+1:]
			}
		}
		if kv["Id"] == "" || kv["LoadState"] != "loaded" {
			continue
		}
		res = append(res, Unit{Name: kv["Id"], Active: kv["ActiveState"], Sub: kv["SubState"]})
	}
	return res
}

var (
	updRe = regexp.MustCompile(`(\d+) updates? can be applied immediately`)
	secRe = regexp.MustCompile(`(\d+) of these updates? (?:is|are) (?:a )?(?:standard )?security updates?`)
)

func updates() Updates {
	var u Updates
	path := "/var/lib/update-notifier/updates-available"
	if fi, err := os.Stat(path); err == nil {
		u.Known = true
		u.Checked = fi.ModTime()
		s := readFile(path)
		if m := updRe.FindStringSubmatch(s); m != nil {
			u.Total = atoi(m[1])
		}
		if m := secRe.FindStringSubmatch(s); m != nil {
			u.Security = atoi(m[1])
		}
	}
	if exists("/var/run/reboot-required") {
		u.RebootRequired = true
		for _, p := range strings.Split(readTrim("/var/run/reboot-required.pkgs"), "\n") {
			if p = strings.TrimSpace(p); p != "" {
				u.RebootPkgs = append(u.RebootPkgs, p)
			}
		}
	}
	return u
}

func ufwState() string {
	conf := readFile("/etc/ufw/ufw.conf")
	if conf == "" {
		return "missing"
	}
	if strings.Contains(conf, "ENABLED=yes") {
		if out, _ := run(2*time.Second, "systemctl", "is-active", "ufw"); strings.TrimSpace(out) == "active" {
			return "on"
		}
	}
	return "off"
}

var methodsRe = regexp.MustCompile(`Permission denied \(([a-z,\-]+)\)`)

// sshMethods asks our own sshd which login methods it offers, by connecting
// with the "none" method. Nothing is authenticated; sshd logs a preauth close.
func sshMethods(user string) []string {
	if user == "" {
		user = "root"
	}
	_, err := run(8*time.Second, "ssh", "-o", "BatchMode=yes", "-o", "PreferredAuthentications=none",
		"-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR",
		"-o", "ConnectTimeout=4", user+"@127.0.0.1", "true")
	var ce *cmdError
	if errors.As(err, &ce) {
		return sshMethodsFromOutput(ce.stderr)
	}
	return nil
}

func sshMethodsFromOutput(s string) []string {
	m := methodsRe.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	return strings.Split(m[1], ",")
}

type bootJSON struct {
	Index      int    `json:"index"`
	BootID     string `json:"boot_id"`
	FirstEntry int64  `json:"first_entry"`
	LastEntry  int64  `json:"last_entry"`
}

type journalEntry struct {
	Message string `json:"MESSAGE"`
	Ident   string `json:"SYSLOG_IDENTIFIER"`
}

// bootEnd reads the tail of a past boot's journal and works out how it ended.
func bootEnd(id string) (string, bool) {
	out, err := run(8*time.Second, "journalctl", "-b", id, "-n", "300", "-o", "json", "--no-pager",
		"SYSLOG_IDENTIFIER=systemd-logind", "+", "SYSLOG_IDENTIFIER=sudo", "+", "SYSLOG_IDENTIFIER=systemd",
		"+", "SYSLOG_IDENTIFIER=systemd-shutdown", "+", "SYSLOG_IDENTIFIER=systemd-journald",
		"+", "SYSLOG_IDENTIFIER=upowerd", "+", "_TRANSPORT=kernel")
	if err != nil && out == "" {
		return "unknown", true
	}
	var clean, reboot, poweroff, lowBatt, powerKey bool
	var sudoCmd string
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		var e journalEntry
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		msg := e.Message
		switch {
		case strings.Contains(msg, "Journal stopped"), strings.Contains(msg, "Syncing filesystems and block devices"),
			strings.Contains(msg, "Reached target final.target"):
			clean = true
		case strings.Contains(msg, "reboot.target") || strings.Contains(msg, "systemd-reboot.service"):
			reboot = true
		case strings.Contains(msg, "poweroff.target") || strings.Contains(msg, "will power off now"):
			poweroff = true
		case strings.Contains(msg, "hibernation is restricted") || (e.Ident == "upowerd" && strings.Contains(msg, "critical")):
			// UPower's critical-battery action tries to hibernate first.
			lowBatt = true
		case strings.Contains(msg, "Power key pressed"):
			powerKey = true
		}
		if e.Ident == "sudo" {
			if i := strings.Index(msg, "COMMAND="); i >= 0 {
				c := msg[i+8:]
				for _, w := range []string{"reboot", "poweroff", "shutdown", "halt"} {
					if f := fields(c); len(f) > 0 && strings.Contains(c, w) {
						f[0] = filepath.Base(f[0])
						sudoCmd = "sudo " + strings.Join(f, " ")
					}
				}
			}
		}
	}
	switch {
	case !clean:
		return "crashed or lost power", false
	case lowBatt:
		return "battery ran out", true
	case powerKey:
		return "power button", true
	case sudoCmd != "":
		return "you ran " + sudoCmd, true
	case reboot:
		return "rebooted", true
	case poweroff:
		return "powered off", true
	}
	return "shut down", true
}

func (r *guardReader) boots() []Boot {
	out, err := run(6*time.Second, "journalctl", "--list-boots", "-o", "json", "--no-pager")
	if err != nil && out == "" {
		return nil
	}
	var bs []bootJSON
	if json.Unmarshal([]byte(out), &bs) != nil {
		return nil
	}
	if len(bs) > 6 {
		bs = bs[len(bs)-6:]
	}
	var res []Boot
	for i := len(bs) - 1; i >= 0; i-- {
		b := bs[i]
		bt := Boot{Index: b.Index, ID: b.BootID, First: time.UnixMicro(b.FirstEntry), Last: time.UnixMicro(b.LastEntry), Clean: true}
		if b.Index != 0 {
			if cached, ok := r.bootEnds[b.BootID]; ok {
				bt.End, bt.Clean = cached.End, cached.Clean
			} else {
				bt.End, bt.Clean = bootEnd(b.BootID)
				r.bootEnds[b.BootID] = bt
			}
		}
		res = append(res, bt)
	}
	return res
}

var uuLineRe = regexp.MustCompile(`^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d),\d+ (\w+) (.*)$`)

func autoUpgrade() (time.Time, string) {
	var last time.Time
	summary := ""
	for _, line := range strings.Split(readFile("/var/log/unattended-upgrades/unattended-upgrades.log"), "\n") {
		m := uuLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02 15:04:05", m[1], time.Local)
		if err != nil {
			continue
		}
		msg := m[3]
		switch {
		case strings.HasPrefix(msg, "Starting unattended upgrades script"):
			last, summary = t, "ran"
		case strings.HasPrefix(msg, "No packages found that can be upgraded"):
			summary = "nothing to install"
		case strings.HasPrefix(msg, "Packages that will be upgraded:"):
			summary = fmt.Sprintf("installed %d packages", len(fields(strings.TrimPrefix(msg, "Packages that will be upgraded:"))))
		case strings.HasPrefix(msg, "All upgrades installed"):
			if summary == "ran" {
				summary = "installed updates"
			}
		case m[2] == "ERROR":
			summary = "error: " + msg
		}
	}
	return last, summary
}

func (r *guardReader) read(now time.Time) Guard {
	if r.bootEnds == nil {
		r.init()
	}
	g := r.last
	g.At = now
	g.Listeners = r.listeners(now)
	if now.Sub(r.fastAt) >= 10*time.Second {
		r.fastAt = now
		g.Sessions = sessions()
		g.Updates = updates()
	}
	if now.Sub(r.slowAt) >= 30*time.Second {
		r.slowAt = now
		g.UFW = ufwState()
		g.Failed = failedUnits()
		g.Services = r.keyServices()
		g.AutoUpgrade.Last, g.AutoUpgrade.Summary = autoUpgrade()
	}
	if now.Sub(r.bootsAt) >= 10*time.Minute {
		r.bootsAt = now
		g.Boots = r.boots()
	}
	if now.Sub(r.probeAt) >= 30*time.Minute {
		r.probeAt = now
		if m := sshMethods(os.Getenv("USER")); m != nil {
			g.SSHMethods = m
		}
	}
	r.last = g
	return g
}
