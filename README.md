# larptop

**A terminal dashboard for a home Linux server running on an old laptop.** It does htop's job
and also watches the things a laptop-as-server needs watched: the charger, the worn battery, the
Wi-Fi link, Tailscale, the firewall, logins, open ports and updates. Has themes,
a mascot, and more animations than a server monitor needs.

![larptop home page, synthwave theme, with the "running hot" demo alert](docs/screenshot.png)

**Built with:** Go · Bubble Tea (input and terminal setup) · its own cell-grid renderer that
only redraws changed cells. Reads everything from `/proc`, `/sys`, `journalctl`, `systemctl`
and sysstat without root. Linux only.

```
larptop            # run it (q quits)
Ctrl-b m           # inside tmux: pop it up over whatever you're doing
```

## Pages

| key | page | what's on it |
|---|---|---|
| 1 | home | CPU per thread, memory and who's using it, power/battery, temperatures, Wi-Fi + traffic, Tailscale, a security summary |
| 2 | procs | the htop part: sort, filter, tree view, apps view, stop/kill |
| 3 | net | Wi-Fi details and access-point switches, traffic graphs, interfaces, tailnet devices |
| 4 | guard | firewall blocks (aimed at you vs. network noise), SSH and sudo activity, listening ports, updates, services, boot history and why each boot ended |
| 5 | 24h | the last 24 hours from sysstat: CPU, RAM, load, network, disk, and when the box was off |

## Keys

Everywhere: `1`-`5`/`tab`/`←→` pages, `t`/`T` theme, `z` chill mode
(screensaver), `a` animations on/off, `h` health report, `u` install updates,
`x` dismiss popups, `?` help, `ctrl+l` redraw, `q` quit.

Procs page: `↑↓ pgup pgdn` move, `/` filter, `s` change sort, `P M T N` sort by
cpu/mem/time/pid, `I` reverse, `v` list/tree/apps, `enter` expand an app,
`k` stop or kill, `K` show kernel threads.

Guard page: `p` marks new open ports as expected, `f` restarts failed services.
24h page: `←→` moves the time cursor (or click a chart).

## Health score

Starts at 100. Each failed check costs points: charger unplugged (-30),
Tailscale or Wi-Fi down (-30), hot CPU, full RAM or disk, firewall off,
password SSH logins, security updates waiting, failed services, a new open
port, and so on. `h` lists every check and how to fix it.

## Alerts

Things going wrong pop up in the corner; critical ones (charger unplugged,
Tailscale/Wi-Fi down, very hot, almost full) also get a red banner and a
terminal bell. Try them without breaking anything: `larptop --demo battery`
(or `hot`, `full`).

## Flags

```
--theme neon|matrix|synthwave|amber|ice
--color auto|true|256|16    force a color mode
--calm                      no idle animations (less CPU and bandwidth)
--no-intro                  skip the boot animation
--page N                    start on page N
--no-bell                   no beep on critical alerts
--transparent               keep your terminal's background
--ascii                     plain ASCII for very basic terminals
--compat                    let Bubble Tea draw (slower; if the screen looks wrong)
--snapshot 120x40           print one frame and exit
--dump                      print everything it collects as JSON
```

## Where things live

- Binary: `~/.local/bin/larptop`
- Settings (theme, etc.): `~/.config/larptop/config.json`. Also takes
  `"timezone"`, `"timezone_label"` and `"screensaver_minutes"`.
- Remembered state (ports that were open on first run): `~/.local/state/larptop/state.json`
- Crash log for the data collectors: `~/.local/state/larptop/crash.log`

## How it works

Everything is read without root: `/proc` and `/sys` every second; `iw`,
`tailscale status --json`, `systemctl` and utmp every few seconds; one long-running
`journalctl -f` for firewall blocks, SSH logins, sudo, OOM kills and Wi-Fi
changes (your user is in the `adm` group); `sadf` for the 24-hour history. To
see which login methods sshd offers, it connects to its own sshd at 127.0.0.1
with the "none" method, which logs one harmless preauth line per check. It
listens on no port and sends nothing anywhere.

Drawing: everything renders into a cell grid, and only the cells that changed
are written to the terminal. Bubble Tea handles input and terminal setup.
Bars move on springs, and frames only run fast while something moves. It
costs about 2% of one core and 16 MB of RAM with animations on.

On the Linux console (the server's own screen) it switches to the console
font's glyphs and loads the theme into the console's 16 colors, then resets
them when it quits.

## Build

Needs Go (see `go.mod` for the version):

```
go test ./...
go build -trimpath -ldflags "-s -w" -o ~/.local/bin/larptop .
```

`tools/shot` is a separate dev tool that turns `--snapshot` output into a PNG,
to check the design without a screen.
