package ui

type Theme struct {
	Name string

	BG, Track, Border, BorderHi Color
	Title, Text, Dim, Faint     Color
	Accent, Accent2, Accent3    Color
	Good, Warn, Crit            Color
	Select                      Color // selected row background

	Bar   []Color // usage bars, low -> high
	Mem   []Color
	Heat  []Color // temperatures, cool -> hot
	Graph []Color // graph fill, bottom -> top
	Down  []Color // network download graph
	Up    []Color // network upload graph
	Logo  []Color // looping logo shimmer
	Rain  [3]Color

	// Console is what we load into the Linux console's 16 color slots.
	Console [16]Color
}

func h(s string) Color { return Hex(s) }

func hs(ss ...string) []Color {
	out := make([]Color, len(ss))
	for i, s := range ss {
		out[i] = Hex(s)
	}
	return out
}

// fillConsole builds the 16 Linux console colors from the theme. Slots 0-7
// double as the only background colors the console has, so they hold the
// background, the border (selection) and the main status colors; 8-15 hold
// the other text tones and gradient midpoints.
func (t *Theme) fillConsole() {
	mid := func(cs []Color) Color { return Grad(cs, 0.5) }
	t.Console = [16]Color{
		t.BG, t.Crit, t.Good, t.Warn, t.Border, t.Accent3, t.Accent, t.Text,
		t.Faint, t.Dim, t.Accent2, t.Title, mid(t.Bar), mid(t.Mem), mid(t.Heat), h("#ffffff"),
	}
}

var Themes = []*Theme{
	{
		Name: "neon",
		BG:   h("#0b0a14"), Track: h("#1b1830"), Border: h("#3b2e66"), BorderHi: h("#ff2bd6"),
		Title: h("#ff4fd8"), Text: h("#e8e6f3"), Dim: h("#8a86a8"), Faint: h("#4a4666"),
		Accent: h("#00e5ff"), Accent2: h("#b388ff"), Accent3: h("#ff2bd6"),
		Good: h("#3dffa2"), Warn: h("#ffd23f"), Crit: h("#ff3860"), Select: h("#2a1f4d"),
		Bar:   hs("#00e5ff", "#7c4dff", "#ff2bd6", "#ff3860"),
		Mem:   hs("#3dffa2", "#00e5ff", "#b388ff", "#ff2bd6"),
		Heat:  hs("#00e5ff", "#3dffa2", "#ffd23f", "#ff8a00", "#ff3860"),
		Graph: hs("#2b1d66", "#7c4dff", "#ff2bd6"),
		Down:  hs("#003f52", "#00b8d4", "#9ff6ff"),
		Up:    hs("#47103f", "#d81b9b", "#ff9ce9"),
		Logo:  hs("#ff2bd6", "#b388ff", "#00e5ff", "#7c4dff"),
		Rain:  [3]Color{h("#e6ffff"), h("#00e5ff"), h("#2a2150")},
	},
	{
		Name: "matrix",
		BG:   h("#020a04"), Track: h("#0a1f10"), Border: h("#13502a"), BorderHi: h("#39ff14"),
		Title: h("#39ff14"), Text: h("#c1ffbc"), Dim: h("#4f9a57"), Faint: h("#1e4a28"),
		Accent: h("#00ff41"), Accent2: h("#9dff8a"), Accent3: h("#d4ff00"),
		Good: h("#00ff41"), Warn: h("#d4ff00"), Crit: h("#ff4b4b"), Select: h("#0f3a1b"),
		Bar:   hs("#0b6623", "#00ff41", "#c8ffbf"),
		Mem:   hs("#0b6623", "#00ff41", "#c8ffbf"),
		Heat:  hs("#00ff41", "#a8ff00", "#d4ff00", "#ff9a00", "#ff4b4b"),
		Graph: hs("#063d14", "#00c832", "#c8ffbf"),
		Down:  hs("#063d14", "#00ff41", "#c8ffbf"),
		Up:    hs("#2b3d06", "#a8ff00", "#eaffb0"),
		Logo:  hs("#008f11", "#00ff41", "#c8ffbf", "#00ff41"),
		Rain:  [3]Color{h("#d8ffd8"), h("#00ff41"), h("#003b12")},
	},
	{
		Name: "synthwave",
		BG:   h("#140a26"), Track: h("#26164a"), Border: h("#4f2c85"), BorderHi: h("#ff7edb"),
		Title: h("#ff7edb"), Text: h("#f4ecff"), Dim: h("#a08cc8"), Faint: h("#4d3a72"),
		Accent: h("#36f9f6"), Accent2: h("#ff8b39"), Accent3: h("#fe4450"),
		Good: h("#72f1b8"), Warn: h("#fede5d"), Crit: h("#fe4450"), Select: h("#34205e"),
		Bar:   hs("#36f9f6", "#ff7edb", "#ff8b39", "#fe4450"),
		Mem:   hs("#72f1b8", "#36f9f6", "#ff7edb", "#fe4450"),
		Heat:  hs("#36f9f6", "#72f1b8", "#fede5d", "#ff8b39", "#fe4450"),
		Graph: hs("#3a1f6b", "#ff7edb", "#fede5d"),
		Down:  hs("#123d55", "#36f9f6", "#b8fffd"),
		Up:    hs("#5a1f3d", "#ff7edb", "#ffd0f2"),
		Logo:  hs("#fede5d", "#ff8b39", "#ff7edb", "#b893ce", "#36f9f6"),
		Rain:  [3]Color{h("#fff0ff"), h("#ff7edb"), h("#3a1f6b")},
	},
	{
		Name: "amber",
		BG:   h("#0c0700"), Track: h("#221600"), Border: h("#5a3a00"), BorderHi: h("#ffb000"),
		Title: h("#ffb000"), Text: h("#ffd27a"), Dim: h("#b07a14"), Faint: h("#553800"),
		Accent: h("#ffb000"), Accent2: h("#ffe0a0"), Accent3: h("#ff8c00"),
		Good: h("#ffcc33"), Warn: h("#ff9900"), Crit: h("#ff4a1a"), Select: h("#3a2600"),
		Bar:   hs("#6b4200", "#ffb000", "#fff0c2"),
		Mem:   hs("#6b4200", "#ffb000", "#fff0c2"),
		Heat:  hs("#ffcc33", "#ffb000", "#ff9900", "#ff6600", "#ff3300"),
		Graph: hs("#3d2600", "#ffb000", "#fff0c2"),
		Down:  hs("#3d2600", "#ffb000", "#fff0c2"),
		Up:    hs("#3d1a00", "#ff8c00", "#ffd9a8"),
		Logo:  hs("#ff8c00", "#ffb000", "#ffe08a", "#ffb000"),
		Rain:  [3]Color{h("#fff4d6"), h("#ffb000"), h("#4d3000")},
	},
	{
		Name: "ice",
		BG:   h("#050b14"), Track: h("#0f1e33"), Border: h("#21406a"), BorderHi: h("#8be9fd"),
		Title: h("#8be9fd"), Text: h("#e6f4ff"), Dim: h("#7d9bb8"), Faint: h("#2c4766"),
		Accent: h("#4cc9f0"), Accent2: h("#a0c4ff"), Accent3: h("#c8b6ff"),
		Good: h("#64ffda"), Warn: h("#ffe66d"), Crit: h("#ff5c8a"), Select: h("#16304f"),
		Bar:   hs("#1d4ed8", "#4cc9f0", "#e0fbff"),
		Mem:   hs("#3a0ca3", "#4361ee", "#4cc9f0", "#e0fbff"),
		Heat:  hs("#4cc9f0", "#64ffda", "#ffe66d", "#ff9f43", "#ff5c8a"),
		Graph: hs("#0b2545", "#4cc9f0", "#e0fbff"),
		Down:  hs("#0b2545", "#4cc9f0", "#e0fbff"),
		Up:    hs("#2a1b54", "#a0c4ff", "#eee6ff"),
		Logo:  hs("#4361ee", "#4cc9f0", "#e0fbff", "#a0c4ff"),
		Rain:  [3]Color{h("#ffffff"), h("#4cc9f0"), h("#16304f")},
	},
}

func init() {
	for _, t := range Themes {
		t.fillConsole()
	}
}

func ThemeByName(name string) (*Theme, int) {
	for i, t := range Themes {
		if t.Name == name {
			return t, i
		}
	}
	return Themes[0], 0
}
