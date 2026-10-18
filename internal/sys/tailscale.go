package sys

import (
	"encoding/json"
	"errors"
	"os/exec"
	"sort"
	"strings"
	"time"
)

type TSPeer struct {
	Key           string
	Name          string
	DNSName       string
	OS            string
	IPs           []string
	Online        bool
	Active        bool // traffic flowing recently
	Direct        bool // CurAddr set = direct connection, otherwise via relay
	ExitNode      bool
	Relay         string // home DERP region
	CurAddr       string
	LastSeen      time.Time
	LastHandshake time.Time
	Rx, Tx        int64
	RxBps, TxBps  float64
}

type Tailscale struct {
	Installed bool
	Err       string
	State     string // Running, Stopped, NeedsLogin, Starting...
	Version   string
	Self      TSPeer
	Peers     []TSPeer
	DNSSuffix string
	Health    []string
	At        time.Time
}

// Up means we're connected to the tailnet.
func (t Tailscale) Up() bool { return t.Installed && t.Err == "" && t.State == "Running" }

type tsPeerJSON struct {
	PublicKey     string
	HostName      string
	DNSName       string
	OS            string
	TailscaleIPs  []string
	Online        bool
	Active        bool
	ExitNode      bool
	Relay         string
	CurAddr       string
	LastSeen      time.Time
	LastHandshake time.Time
	RxBytes       int64
	TxBytes       int64
}

type tsStatusJSON struct {
	Version        string
	BackendState   string
	MagicDNSSuffix string
	Health         []string
	Self           *tsPeerJSON
	Peer           map[string]*tsPeerJSON
}

type tsReader struct {
	prev  map[string][2]int64
	prevT time.Time
}

func convPeer(key string, p *tsPeerJSON) TSPeer {
	name := p.HostName
	if dn := strings.TrimSuffix(p.DNSName, "."); dn != "" {
		// MagicDNS name is what you actually type; first label only.
		if i := strings.IndexByte(dn, '.'); i > 0 {
			dn = dn[:i]
		}
		if name == "" || name == "localhost" {
			name = dn
		}
	}
	return TSPeer{
		Key: key, Name: name, DNSName: strings.TrimSuffix(p.DNSName, "."), OS: p.OS, IPs: p.TailscaleIPs,
		Online: p.Online, Active: p.Active, Direct: p.CurAddr != "", ExitNode: p.ExitNode,
		Relay: p.Relay, CurAddr: p.CurAddr, LastSeen: p.LastSeen, LastHandshake: p.LastHandshake,
		Rx: p.RxBytes, Tx: p.TxBytes,
	}
}

func (r *tsReader) read(now time.Time) Tailscale {
	t := Tailscale{At: now}
	if _, err := exec.LookPath("tailscale"); err != nil {
		return t
	}
	t.Installed = true
	out, err := run(4*time.Second, "tailscale", "status", "--json")
	if err != nil && out == "" {
		var ce *cmdError
		if errors.As(err, &ce) {
			t.Err = ce.stderr
		} else {
			t.Err = err.Error()
		}
		return t
	}
	var st tsStatusJSON
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Err = "can't read tailscale status"
		return t
	}
	t.State, t.Version, t.DNSSuffix, t.Health = st.BackendState, st.Version, st.MagicDNSSuffix, st.Health
	if i := strings.IndexByte(t.Version, '-'); i > 0 {
		t.Version = t.Version[:i]
	}
	if st.Self != nil {
		t.Self = convPeer("self", st.Self)
	}
	dt := now.Sub(r.prevT).Seconds()
	cur := map[string][2]int64{}
	for k, p := range st.Peer {
		if p == nil {
			continue
		}
		tp := convPeer(k, p)
		if prev, ok := r.prev[k]; ok && dt > 0 && tp.Rx >= prev[0] && tp.Tx >= prev[1] {
			tp.RxBps = float64(tp.Rx-prev[0]) / dt
			tp.TxBps = float64(tp.Tx-prev[1]) / dt
		}
		cur[k] = [2]int64{tp.Rx, tp.Tx}
		t.Peers = append(t.Peers, tp)
	}
	r.prev, r.prevT = cur, now
	sort.Slice(t.Peers, func(i, j int) bool {
		a, b := t.Peers[i], t.Peers[j]
		if a.Online != b.Online {
			return a.Online
		}
		if a.Active != b.Active {
			return a.Active
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return t
}
