package sys

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestAppName(t *testing.T) {
	cases := []struct {
		comm string
		argv []string
		want string
	}{
		{"claude", []string{"claude"}, "claude"},
		{"npm exec rea-ag", []string{"npm exec rea-agents@6.5.0 mcp"}, "rea-agents"},
		{"sh", []string{"sh", "-c", "'rea' mcp"}, "rea"},
		{"MainThread", []string{"node", "/home/bucks/.npm/_npx/ad9a/node_modules/.bin/rea", "mcp"}, "rea"},
		{"node", []string{"node", "/srv/app/dist/index.js"}, "app"},
		{"python3", []string{"/usr/bin/python3", "/usr/share/unattended-upgrades/unattended-upgrade-shutdown", "--wait-for-signal"}, "unattended-upgrade-shutdown"},
		{"python3", []string{"python3", "-m", "http.server", "8000"}, "http"},
		{"systemd-journal", []string{"/usr/lib/systemd/systemd-journald"}, "systemd-journald"},
		{"sshd", []string{"sshd: bucks@pts/0"}, "sshd"},
		{"bash", []string{"-bash"}, "bash"},
		{"tmux: server", []string{"tmux: server"}, "tmux"},
		{"npx", []string{"npx", "-y", "@scope/cool-tool@1.2.3", "serve"}, "cool-tool"},
		{"java", []string{"java", "-Xmx1g", "-jar", "/opt/minecraft/server.jar"}, "minecraft"},
	}
	for _, c := range cases {
		if got := AppName(c.comm, c.argv); got != c.want {
			t.Errorf("AppName(%q, %q) = %q, want %q", c.comm, c.argv, got, c.want)
		}
	}
}

func TestGroupProcs(t *testing.T) {
	ps := []Proc{
		{PID: 1, PPID: 0, App: "systemd"},
		{PID: 10, PPID: 1, App: "bash"},
		{PID: 20, PPID: 10, App: "claude", RSS: 400},
		{PID: 21, PPID: 20, App: "rea-agents", RSS: 80},
		{PID: 22, PPID: 21, App: "rea", RSS: 1},
		{PID: 23, PPID: 22, App: "rea", RSS: 270},
		{PID: 30, PPID: 10, App: "claude", RSS: 300},
		{PID: 2, PPID: 0, App: "kthreadd", Kernel: true},
	}
	gs := GroupProcs(ps)
	got := map[string]int{}
	for _, g := range gs {
		got[g.Name] = len(g.PIDs)
	}
	want := map[string]int{"claude": 2, "rea-agents": 3, "systemd": 1, "bash": 1, "kernel": 1}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("group %s has %d procs, want %d (all: %v)", k, got[k], v, got)
		}
	}
	if gs[0].Name != "claude" || gs[0].RSS != 700 {
		t.Errorf("biggest group = %s %d, want claude 700", gs[0].Name, gs[0].RSS)
	}
}

func TestParseEntry(t *testing.T) {
	mk := func(transport, ident, msg string) rawEntry {
		b, _ := json.Marshal(msg)
		return rawEntry{Realtime: "1792322273872206", Transport: transport, Ident: ident, Message: b}
	}
	cases := []struct {
		e     rawEntry
		kind  EventKind
		noise bool
		text  string
	}{
		{mk("kernel", "", "[UFW BLOCK] IN=wlp108s0 OUT= MAC=01:00:5e:00:00:01:54:9f:c6:82:ad:37:08:00 SRC=10.10.9.254 DST=224.0.0.1 LEN=32 TOS=0x00 PREC=0xC0 TTL=1 ID=17217 PROTO=2 "), EvFirewall, true, ""},
		{mk("kernel", "", "[UFW BLOCK] IN=wlp108s0 OUT= MAC=08:00:27:aa:bb:cc:54:9f:c6:82:ad:37:08:00 SRC=192.168.96.23 DST=192.168.96.67 LEN=60 PROTO=TCP SPT=51544 DPT=22 WINDOW=64240 RES=0x00 SYN URGP=0 "), EvFirewall, false, "192.168.96.23 -> TCP :22"},
		{mk("kernel", "", "[UFW BLOCK] IN=wlp108s0 OUT= MAC=ff:ff:ff:ff:ff:ff:54:9f:c6:82:ad:37:08:00 SRC=192.168.96.9 DST=192.168.96.255 LEN=78 PROTO=UDP SPT=137 DPT=137 LEN=58 "), EvFirewall, true, ""},
		{mk("syslog", "sshd", "Accepted publickey for bucks from 100.101.152.59 port 54763 ssh2: ED25519 SHA256:x"), EvSSHLogin, false, "bucks logged in from 100.101.152.59 (publickey)"},
		{mk("syslog", "sshd", "Failed password for invalid user admin from 192.168.96.23 port 4242 ssh2"), EvSSHFail, false, "failed password for admin from 192.168.96.23"},
		{mk("syslog", "sudo", "   bucks : TTY=pts/3 ; PWD=/home/bucks ; USER=root ; COMMAND=/usr/bin/apt full-upgrade"), EvSudo, false, "/usr/bin/apt full-upgrade"},
		{mk("kernel", "", "Out of memory: Killed process 4242 (node) total-vm:1234kB, anon-rss:999kB"), EvOOM, false, "node (pid 4242) killed: out of memory"},
		{mk("kernel", "", "wlp108s0: authenticate with 24:a5:2c:bc:85:12 (local address=dc:71:96:2c:01:d2)"), EvWiFi, false, "auth 24:a5:2c:bc:85:12"},
		{mk("kernel", "", "wlp108s0: associated"), EvWiFi, false, "associated"},
	}
	for _, c := range cases {
		ev, ok := parseEntry(c.e)
		if !ok {
			t.Errorf("parseEntry(%q) not recognized", c.e.msg())
			continue
		}
		if ev.Kind != c.kind || ev.Noise != c.noise || (c.text != "" && ev.Text != c.text) {
			t.Errorf("parseEntry(%q) = kind %d noise %v text %q", c.e.msg(), ev.Kind, ev.Noise, ev.Text)
		}
	}
	if _, ok := parseEntry(mk("syslog", "sshd", "Connection closed by authenticating user bucks 127.0.0.1 port 5555 [preauth]")); ok {
		t.Error("our own localhost probe should be ignored")
	}
}

func TestWiFiTracker(t *testing.T) {
	var w wifiTracker
	steps := []struct{ text, boot, want string }{
		{"auth 70:fd:45:1a:00:51", "b1", ""}, {"associated", "b1", "connected to AP …00:51"},
		{"auth 24:a5:2c:bc:85:11", "b1", ""}, {"associated", "b1", "switched to AP …85:11"},
		{"auth 24:a5:2c:bc:85:11", "b1", ""}, {"associated", "b1", "reconnected to AP …85:11"},
		{"auth 24:a5:2c:bc:85:11", "b2", ""}, {"associated", "b2", "connected to AP …85:11"},
	}
	for _, st := range steps {
		ev := Event{Kind: EvWiFi, Text: st.text}
		emit := w.feed(&ev, st.boot)
		if st.want == "" && emit {
			t.Errorf("%q should not emit", st.text)
		}
		if st.want != "" && (!emit || ev.Text != st.want) {
			t.Errorf("%q -> %q (emit %v), want %q", st.text, ev.Text, emit, st.want)
		}
	}
}

func TestFreqToChannel(t *testing.T) {
	for f, want := range map[int]int{2412: 1, 2437: 6, 5320: 64, 5180: 36, 5955: 1} {
		if ch, _ := freqToChannel(f); ch != want {
			t.Errorf("freqToChannel(%d) = %d, want %d", f, ch, want)
		}
	}
}

// TestLiveJournal reads the real journal for a moment. Run with LARPTOP_LIVE=1.
func TestLiveJournal(t *testing.T) {
	if os.Getenv("LARPTOP_LIVE") == "" {
		t.Skip("set LARPTOP_LIVE=1")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	counts := map[EventKind]int{}
	var st JournalStatus
	FollowJournal(ctx, 24*time.Hour, func(evs []Event, s JournalStatus) {
		st = s
		for _, e := range evs {
			counts[e.Kind]++
		}
	})
	t.Logf("status %+v counts fw=%d sshLogin=%d sshFail=%d sudo=%d oom=%d wifi=%d", st, counts[EvFirewall],
		counts[EvSSHLogin], counts[EvSSHFail], counts[EvSudo], counts[EvOOM], counts[EvWiFi])
	if counts[EvFirewall] == 0 {
		t.Error("expected some firewall events in the last 24h")
	}
}
