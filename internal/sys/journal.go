package sys

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type EventKind int

const (
	EvFirewall EventKind = iota
	EvSSHLogin
	EvSSHFail
	EvSudo
	EvSudoFail
	EvOOM
	EvWiFi
)

type Event struct {
	T    time.Time
	Kind EventKind
	Live bool // happened while larptop was running, not loaded from history

	// Firewall blocks.
	Src, Dst, Proto, Iface string
	SPort, DPort           int
	Noise                  bool // multicast/broadcast chatter, not aimed at us

	// SSH and sudo.
	User, From, Method string

	Text string // short human summary
}

// JournalStatus tells the UI whether the event feed works.
type JournalStatus struct {
	OK  bool
	Err string
}

type rawEntry struct {
	Cursor    string          `json:"__CURSOR"`
	Boot      string          `json:"_BOOT_ID"`
	Realtime  string          `json:"__REALTIME_TIMESTAMP"`
	Transport string          `json:"_TRANSPORT"`
	Ident     string          `json:"SYSLOG_IDENTIFIER"`
	Message   json.RawMessage `json:"MESSAGE"`
}

func (e rawEntry) msg() string {
	if len(e.Message) == 0 {
		return ""
	}
	if e.Message[0] == '"' {
		var s string
		_ = json.Unmarshal(e.Message, &s)
		return s
	}
	// Non-UTF-8 messages come as byte arrays.
	var b []byte
	var nums []int
	if json.Unmarshal(e.Message, &nums) == nil {
		for _, n := range nums {
			b = append(b, byte(n))
		}
	}
	return string(b)
}

var (
	sshAcceptRe  = regexp.MustCompile(`^Accepted (\S+) for (\S+) from (\S+) port`)
	sshFailRe    = regexp.MustCompile(`^Failed (\S+) for (?:invalid user )?(\S+) from (\S+) port`)
	sshInvalidRe = regexp.MustCompile(`^Invalid user (\S*) from (\S+) port`)
	sudoCmdRe    = regexp.MustCompile(`^\s*(\S+) : .*COMMAND=(.*)$`)
	sudoFailRe   = regexp.MustCompile(`^\s*(\S+) : (\d+ incorrect password attempts?)`)
	oomRe        = regexp.MustCompile(`Killed process (\d+) \(([^)]*)\)`)
	wifiRe       = regexp.MustCompile(`^(\w+): (disconnect from AP \S+ for new auth to \S+|associated|deauthenticating from \S+ by local choice|Connection to AP \S+ lost|authenticate with \S+)`)
)

// wifiTracker turns the kernel's authenticate/associated lines into
// "connected / switched AP / reconnected" events.
type wifiTracker struct{ boot, pending, last string }

func shortAP(bssid string) string {
	if len(bssid) > 5 {
		return "…" + bssid[len(bssid)-5:]
	}
	return bssid
}

func (w *wifiTracker) feed(ev *Event, boot string) bool {
	if boot != w.boot {
		w.boot, w.pending, w.last = boot, "", ""
	}
	switch {
	case strings.HasPrefix(ev.Text, "auth "):
		w.pending = strings.TrimPrefix(ev.Text, "auth ")
		return false
	case ev.Text == "associated":
		ap := w.pending
		switch {
		case w.last == "":
			ev.Text = "connected to AP " + shortAP(ap)
		case ap != w.last:
			ev.Text = "switched to AP " + shortAP(ap)
		default:
			ev.Text = "reconnected to AP " + shortAP(ap)
		}
		w.last = ap
	}
	return true
}

// ProtoName turns UFW's PROTO= value into a name.
func ProtoName(p string) string {
	switch p {
	case "1":
		return "ICMP"
	case "2":
		return "IGMP"
	case "58":
		return "ICMPv6"
	}
	return p
}

// NoiseWhat explains common background chatter in plain words.
func NoiseWhat(e Event) string {
	switch {
	case e.Proto == "2" || e.Proto == "IGMP":
		return "router multicast check"
	case e.DPort == 5353:
		return "device discovery (mDNS)"
	case e.DPort == 1900:
		return "UPnP discovery"
	case e.DPort == 137 || e.DPort == 138:
		return "Windows network browsing"
	case e.DPort == 67 || e.DPort == 68:
		return "DHCP"
	case e.DPort == 5355:
		return "Windows name lookup (LLMNR)"
	case e.DPort == 3702:
		return "printer/device discovery"
	case e.DPort == 546 || e.DPort == 547:
		return "IPv6 DHCP"
	}
	return "broadcast"
}

var noisePorts = map[int]bool{5353: true, 1900: true, 137: true, 138: true, 67: true, 68: true, 5355: true, 3702: true, 546: true, 547: true}

func parseUFW(m string, ev *Event) {
	for _, tok := range strings.Fields(m) {
		k, v, ok := strings.Cut(tok, "=")
		if !ok {
			continue
		}
		switch k {
		case "IN":
			ev.Iface = v
		case "SRC":
			ev.Src = v
		case "DST":
			ev.Dst = v
		case "PROTO":
			ev.Proto = v
		case "SPT":
			ev.SPort, _ = strconv.Atoi(v)
		case "DPT":
			ev.DPort, _ = strconv.Atoi(v)
		case "MAC":
			// Destination MAC is the first 6 octets: multicast/broadcast frames are noise.
			if strings.HasPrefix(v, "01:00:5e") || strings.HasPrefix(v, "33:33") || strings.HasPrefix(v, "ff:ff:ff:ff:ff:ff") {
				ev.Noise = true
			}
		}
	}
	if ip := net.ParseIP(ev.Dst); ip != nil && (ip.IsMulticast() || ip.Equal(net.IPv4bcast) || strings.HasSuffix(ev.Dst, ".255")) {
		ev.Noise = true
	}
	if ev.Proto == "2" || (ev.Proto == "UDP" && noisePorts[ev.DPort]) {
		ev.Noise = true
	}
	ev.Proto = ProtoName(ev.Proto)
	ev.Text = ev.Src + " -> " + ev.Proto
	if ev.DPort > 0 {
		ev.Text += " :" + strconv.Itoa(ev.DPort)
	}
}

func isLocal(addr string) bool {
	ip := net.ParseIP(addr)
	return ip != nil && ip.IsLoopback()
}

// parseEntry turns one journal entry into an event, or false if it's not interesting.
func parseEntry(e rawEntry) (Event, bool) {
	us, _ := strconv.ParseInt(e.Realtime, 10, 64)
	ev := Event{T: time.UnixMicro(us)}
	m := e.msg()
	switch {
	case e.Transport == "kernel":
		switch {
		case strings.HasPrefix(m, "[UFW BLOCK]"):
			ev.Kind = EvFirewall
			parseUFW(m, &ev)
			return ev, true
		case strings.Contains(m, "Killed process"):
			if sm := oomRe.FindStringSubmatch(m); sm != nil {
				ev.Kind, ev.Text = EvOOM, sm[2]+" (pid "+sm[1]+") killed: out of memory"
				return ev, true
			}
		default:
			if sm := wifiRe.FindStringSubmatch(m); sm != nil {
				ev.Kind, ev.Iface = EvWiFi, sm[1]
				switch {
				case strings.HasPrefix(sm[2], "authenticate with "):
					// Remember which AP we're joining; "associated" follows.
					ev.Text = "auth " + strings.TrimPrefix(sm[2], "authenticate with ")
				case sm[2] == "associated":
					ev.Text = "associated"
				case strings.HasPrefix(sm[2], "disconnect from AP"):
					return ev, false // a roam; the association that follows says where to
				default:
					ev.Text = "lost connection"
				}
				return ev, true
			}
		}
	case e.Ident == "sshd" || e.Ident == "sshd-session":
		if sm := sshAcceptRe.FindStringSubmatch(m); sm != nil {
			ev.Kind, ev.Method, ev.User, ev.From = EvSSHLogin, sm[1], sm[2], sm[3]
			ev.Text = sm[2] + " logged in from " + sm[3] + " (" + sm[1] + ")"
			return ev, true
		}
		if sm := sshFailRe.FindStringSubmatch(m); sm != nil && !isLocal(sm[3]) {
			ev.Kind, ev.Method, ev.User, ev.From = EvSSHFail, sm[1], sm[2], sm[3]
			ev.Text = "failed " + sm[1] + " for " + sm[2] + " from " + sm[3]
			return ev, true
		}
		if sm := sshInvalidRe.FindStringSubmatch(m); sm != nil && !isLocal(sm[2]) {
			ev.Kind, ev.User, ev.From = EvSSHFail, sm[1], sm[2]
			ev.Text = "unknown user " + sm[1] + " from " + sm[2]
			return ev, true
		}
	case e.Ident == "sudo":
		if sm := sudoCmdRe.FindStringSubmatch(m); sm != nil {
			ev.Kind, ev.User = EvSudo, sm[1]
			ev.Text = strings.TrimSpace(sm[2])
			return ev, true
		}
		if sm := sudoFailRe.FindStringSubmatch(m); sm != nil {
			ev.Kind, ev.User, ev.Text = EvSudoFail, sm[1], sm[2]
			return ev, true
		}
	}
	return ev, false
}

// syncBuf is a bytes.Buffer safe to write from exec's copier goroutine.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// FollowJournal streams interesting journal events, starting with the last
// `since` worth of history. It calls emit with batches and restarts
// journalctl if it dies.
func FollowJournal(ctx context.Context, since time.Duration, emit func([]Event, JournalStatus)) {
	start := time.Now()
	cursor := ""
	for ctx.Err() == nil {
		args := []string{"-f", "-o", "json", "--no-pager"}
		if cursor != "" {
			args = append(args, "--after-cursor", cursor)
		} else {
			args = append(args, "--since", "-"+strconv.Itoa(int(since.Minutes()))+"min")
		}
		args = append(args, "_TRANSPORT=kernel", "+", "SYSLOG_IDENTIFIER=sshd", "+", "SYSLOG_IDENTIFIER=sshd-session",
			"+", "SYSLOG_IDENTIFIER=sudo")
		cmd := exec.CommandContext(ctx, "journalctl", args...)
		stderr := &syncBuf{}
		cmd.Stderr = stderr
		out, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			emit(nil, JournalStatus{Err: "can't run journalctl"})
			return
		}
		lines := make(chan []byte, 256)
		go func() {
			sc := bufio.NewScanner(out)
			sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
			for sc.Scan() {
				b := append([]byte(nil), sc.Bytes()...)
				lines <- b
			}
			close(lines)
		}()
		var wt wifiTracker
		tick := time.NewTicker(time.Second)
		var batch []Event
		sentOK := false
		flush := func() {
			if len(batch) > 0 || !sentOK {
				st := JournalStatus{OK: true}
				if s := stderr.String(); strings.Contains(s, "insufficient permissions") || strings.Contains(s, "No journal files") {
					st = JournalStatus{Err: "no permission to read the system journal (needs the adm group)"}
				}
				emit(batch, st)
				batch, sentOK = nil, true
			}
		}
	loop:
		for {
			select {
			case b, ok := <-lines:
				if !ok {
					break loop
				}
				var e rawEntry
				if json.Unmarshal(b, &e) != nil {
					continue
				}
				cursor = e.Cursor
				if ev, ok := parseEntry(e); ok {
					if ev.Kind == EvWiFi && !wt.feed(&ev, e.Boot) {
						continue
					}
					ev.Live = ev.T.After(start.Add(-2 * time.Second))
					batch = append(batch, ev)
					if len(batch) >= 2000 {
						flush()
					}
				}
			case <-tick.C:
				flush()
			case <-ctx.Done():
				break loop
			}
		}
		tick.Stop()
		flush()
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return
		}
		emit(nil, JournalStatus{Err: "journalctl stopped: " + strings.TrimSpace(stderr.String())})
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
	}
}
