package sys

import (
	"net"
	"sort"
	"strings"
	"time"
)

type Iface struct {
	Name    string
	Kind    string // wifi, ethernet, tailscale, loopback, virtual
	Up      bool
	RxBps   float64 // bytes per second
	TxBps   float64
	RxTotal uint64 // since boot
	TxTotal uint64
	IPs     []string
}

type Net struct {
	Ifaces []Iface
	Main   string // interface with the default route
}

func (n Net) Get(name string) (Iface, bool) {
	for _, i := range n.Ifaces {
		if i.Name == name {
			return i, true
		}
	}
	return Iface{}, false
}

// Tailscale returns the tailscale0-style interface if there is one.
func (n Net) Tailscale() (Iface, bool) {
	for _, i := range n.Ifaces {
		if i.Kind == "tailscale" {
			return i, true
		}
	}
	return Iface{}, false
}

type netCounters struct{ rx, tx uint64 }

type netReader struct {
	up       map[string]bool
	upAt     time.Time
	prev     map[string]netCounters
	prevT    time.Time
	ips      map[string][]string
	ipsAt    time.Time
	main     string
	kinds    map[string]string
	routesAt time.Time
}

func ifaceKind(name string) string {
	switch {
	case name == "lo":
		return "loopback"
	case exists("/sys/class/net/"+name+"/wireless") || exists("/sys/class/net/"+name+"/phy80211"):
		return "wifi"
	case strings.HasPrefix(name, "tailscale"):
		return "tailscale"
	case strings.HasPrefix(name, "docker"), strings.HasPrefix(name, "br-"), strings.HasPrefix(name, "veth"),
		strings.HasPrefix(name, "virbr"), strings.HasPrefix(name, "lxc"), strings.HasPrefix(name, "p2p"):
		return "virtual"
	case exists("/sys/class/net/" + name + "/device"):
		return "ethernet"
	}
	return "virtual"
}

func defaultRouteIface() string {
	for _, line := range strings.Split(readFile("/proc/net/route"), "\n")[1:] {
		f := fields(line)
		if len(f) > 2 && f[1] == "00000000" && f[7] == "00000000" {
			return f[0]
		}
	}
	return ""
}

func (r *netReader) read(now time.Time) Net {
	if r.prev == nil {
		r.prev = map[string]netCounters{}
		r.kinds = map[string]string{}
	}
	if now.Sub(r.routesAt) > 10*time.Second {
		r.main = defaultRouteIface()
		r.routesAt = now
	}
	if now.Sub(r.ipsAt) > 10*time.Second {
		r.ips = map[string][]string{}
		if ifs, err := net.Interfaces(); err == nil {
			for _, inf := range ifs {
				addrs, _ := inf.Addrs()
				for _, a := range addrs {
					s := a.String()
					if i := strings.IndexByte(s, '/'); i > 0 {
						s = s[:i]
					}
					if strings.HasPrefix(s, "fe80:") {
						continue
					}
					r.ips[inf.Name] = append(r.ips[inf.Name], s)
				}
			}
		}
		r.ipsAt = now
	}
	refreshUp := now.Sub(r.upAt) >= 5*time.Second
	if refreshUp {
		r.upAt = now
		r.up = map[string]bool{}
	}
	dt := now.Sub(r.prevT).Seconds()
	var n Net
	n.Main = r.main
	cur := map[string]netCounters{}
	for _, line := range strings.Split(readFile("/proc/net/dev"), "\n")[2:] {
		i := strings.IndexByte(line, ':')
		if i < 0 {
			continue
		}
		name := strings.TrimSpace(line[:i])
		f := fields(line[i+1:])
		if len(f) < 9 {
			continue
		}
		c := netCounters{atou(f[0]), atou(f[8])}
		cur[name] = c
		kind, ok := r.kinds[name]
		if !ok {
			kind = ifaceKind(name)
			r.kinds[name] = kind
		}
		ifc := Iface{Name: name, Kind: kind, RxTotal: c.rx, TxTotal: c.tx, IPs: r.ips[name]}
		up, ok := r.up[name]
		if !ok {
			up = readTrim("/sys/class/net/"+name+"/operstate") != "down"
			r.up[name] = up
		}
		ifc.Up = up
		if p, ok := r.prev[name]; ok && dt > 0 && c.rx >= p.rx && c.tx >= p.tx {
			ifc.RxBps = float64(c.rx-p.rx) / dt
			ifc.TxBps = float64(c.tx-p.tx) / dt
		}
		n.Ifaces = append(n.Ifaces, ifc)
	}
	r.prev, r.prevT = cur, now
	sort.SliceStable(n.Ifaces, func(i, j int) bool {
		return ifaceRank(n.Ifaces[i], n.Main) < ifaceRank(n.Ifaces[j], n.Main)
	})
	return n
}

func ifaceRank(i Iface, main string) int {
	if i.Name == main {
		return 0
	}
	switch i.Kind {
	case "wifi", "ethernet":
		return 1
	case "tailscale":
		return 2
	case "virtual":
		return 3
	}
	return 4
}
