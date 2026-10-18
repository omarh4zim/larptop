# larptop dev notes

What was built, how it works inside, and what to know before changing it.
User-facing docs are in README.md; the server-side log is `~/server/notes/log.md`.

## Status (2026-10-18)

- v1.0.0, built in one session and installed at `~/.local/bin/larptop`.
- Tested in a private tmux server: all five pages, help/health/kill/run
  dialogs, theme switching, chill mode, a resize (120x40 to 100x30 and back),
  and the `u` flow (sudo prompt cancelled, larptop came back and redrew).
  Snapshots checked at 80x24, 100x30, 120x40 and 200x50, and in console mode
  (`TERM=linux`).
- **Not yet seen on real screens**: the tablet's own console (tty1,
  TerminusBold 16x32 font, 120x40) and the user's SSH apps (Windows Terminal,
  VS Code, Termius). Ask the user how it looks there.
- Settings and state written during testing were deleted, so the user's
  first run sets the known-ports baseline.

## Code map

- `main.go`: flags, terminal/color detection, program setup, `--snapshot`,
  `--dump`. `LARPTOP_CPUPROFILE=/path` writes a CPU profile.
- `internal/sys`: one file per data source, plus `collector.go`, which runs
  them on their own schedules: 1 s sample, 5 s Tailscale and guard, a
  long-running `journalctl -f`, 10 min sysstat. Every goroutine is wrapped
  in recover; crashes go to `~/.local/state/larptop/crash.log`.
- `internal/ui`: cell canvas, colors, renderers (`Render` for snapshots and
  `--compat`, `Diff` for live use), glyph sets (Unicode, console, ASCII),
  themes with their 16-color console palettes, widgets, fonts, springs,
  effects.
- `internal/app`: the Bubble Tea model. Pages: `home.go`, `procs.go`,
  `netpage.go`, `guardpage.go`, `h24.go`. Also `alerts.go`, `health.go`,
  `mascot.go`, `intro.go`, `chill.go`, `overlays.go`, `keys.go`.
- `tools/shot`: separate Go module. Renders ANSI captures to PNG with
  DejaVu Sans Mono, to check the design without a screen.

## How it draws (read this before touching rendering)

Bubble Tea v2.1's renderer takes the view as one string and re-parses it
every time it changes. With the logo shimmer and gliding bars that cost
**10.8% of a core** at 120x40.

So larptop gives Bubble Tea a constant `" "` view. Bubble Tea still does raw
mode, alt screen, mouse, focus reporting and resize, but has nothing to draw.
larptop writes only the changed cells itself (`ui.Renderer.Diff`, called
from `View()`) in a single write per frame.

When Bubble Tea redraws its own (empty) view (at start, after a resize,
after `tea.ExecProcess` returns), its erase lands after our next frame.
`Model.owe()` therefore schedules full repaints 150 ms and 600 ms later.
`ctrl+l` forces one. `--compat` goes back to letting Bubble Tea draw.

Turning the renderer off with `tea.WithoutRenderer` is not an option: it
also skips raw mode, so keys stop working.

Result: about **2.2% of one core** and 16 MB RSS at 120x40 with animations
on, plus a `journalctl -f` child of ~29 MB (mostly mapped journal files).

Frame pacing (`frameInterval`):

| state | rate |
|---|---|
| intro, chill, page slide, toasts | 30 fps |
| springs gliding after new data | 20 fps |
| ambient effects (shimmer, pulses, blinks) | 8 fps |
| calm mode or terminal unfocused | 2 fps |

Springs settle when they're within 0.1 of their target (they hold 0-100
values).

## Data sources and gotchas

- **No root, anywhere.** The journal is readable because the user is in the
  `adm` group.
- **Logged-in sessions**: parsed straight from utmp, because `who` output
  changes with the locale.
- **SSH login methods**: a "none" auth probe to 127.0.0.1 every 30 min. It
  logs one preauth line; the event parser ignores loopback.
- **New-port alarms**:
  - Unconnected UDP sockets in the ephemeral range without a known label
    are treated as clients. `apt`/DNS lookups were causing false alarms.
  - A port has to stay open 30 s before it counts as new.
  - Tailscale's peerapi port (random on every restart) and the DHCP client
    are always expected.
  - The baseline is whatever was exposed on the first run (`state.json`).
- **Wi-Fi events**: the kernel logs `authenticate with <bssid>` then
  `associated`, often with no disconnect line. A per-boot tracker turns
  these into "connected / switched to AP …xx:xx / reconnected".
- **Why a boot ended**: read from the tail of each past boot's journal
  (logind, sudo, systemd, kernel lines). "hibernation is restricted" right
  before "will power off now" is UPower's critical-battery action. That's
  how the 2026-10-17 22:25 UTC shutdown was identified as "battery ran out".
- **Console font**: `Uni2-TerminusBold32x16` has no braille, eighth blocks
  or half blocks (checked by parsing the PSF unicode table), so console mode
  uses `ConsoleGlyphs`: shade blocks for graphs and the box-drawing "Calvin"
  logo. The palette is set with OSC `P`, reset with OSC `R`. The true-color
  capability query is skipped there.
- **App names and grouping**:
  - `AppName` names interpreters after the script they run, `npm exec`
    after the package, and `sh -c` wrappers after the wrapped command.
  - A child joins its parent's group when the names match (`rea` ~
    `rea-agents`), and same-name groups merge (`claude ×4`).
- **Process list**: refreshed every second on the procs page, every 3 s
  elsewhere (`sys.ProcsFast`).

## Testing

```
export PATH=$HOME/.local/go/bin:$PATH
go test ./...                       # parsers, app names, grouping, wifi tracker
LARPTOP_LIVE=1 go test ./internal/sys -run Live -v   # reads the real journal
larptop --snapshot 120x40 --page 4  # one frame; add --theme, --demo battery|hot|full
TERM=linux larptop --snapshot 120x40               # console mode
(cd tools/shot && go build -o /tmp/shot .) && /tmp/shot -in frame.ansi -out frame.png
```

To test interactively, run it in a private tmux server, then send keys and
capture the screen:

```
tmux -L larptest -f /dev/null new-session -d -s t -x 120 -y 40 larptop
tmux -L larptest send-keys -t t 2
tmux -L larptest capture-pane -t t -e -p -N > frame.ansi
```

Kill dialogs in tests can land on real processes (Claude's included); press
Esc, never `t` or `9`.

## Ideas, not built

- The extras offered to the user: the tablet screen running larptop 24/7,
  phone alerts (sends data out, so only with an explicit OK), and a
  tailnet-only web version.
- Smooth graphs on tty1: build a 512-glyph PSF from the Terminus font plus
  the filled-braille patterns and blocks, and load it with `setfont`. The tty
  owner can do that without root. Restore the font on exit.
- Keep a small history file for temperatures, battery and Wi-Fi signal
  (sysstat doesn't record them; larptop only remembers while running).
