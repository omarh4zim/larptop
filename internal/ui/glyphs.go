package ui

// Glyphs is the set of characters we draw with. Rich terminals get braille
// and eighth blocks; the Linux console font only has full and shade blocks,
// so graphs and bars fall back to those.
type Glyphs struct {
	Unicode bool

	TL, TR, BL, BR, H, V       rune // panel borders
	HTL, HTR, HBL, HBR, HH, HV rune // heavy borders for alerts
	TeeL, TeeR                 rune

	Full    rune
	Left8   []rune // partial cells for bars, index = eighths filled (0..7)
	Quarter []rune // fallback partials by quarter (0..3)
	Low8    []rune // vertical levels for sparklines (1..8 eighths)
	Shade   []rune // density levels, empty to full
	Braille bool
	Halves  bool // ▀ ▄ available

	Dot, Ring, Check, Cross, Up, Down, Left, Right rune
	Deg, Bullet, Mid, Ellipsis, Warn, Play, Tri    rune
	Lightning                                      rune
}

var UnicodeGlyphs = Glyphs{
	Unicode: true,
	TL:      '╭', TR: '╮', BL: '╰', BR: '╯', H: '─', V: '│',
	HTL: '┏', HTR: '┓', HBL: '┗', HBR: '┛', HH: '━', HV: '┃',
	TeeL: '├', TeeR: '┤',
	Full:    '█',
	Left8:   []rune{' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉'},
	Quarter: []rune{' ', '▎', '▌', '▊'},
	Low8:    []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'},
	Shade:   []rune{' ', '░', '▒', '▓', '█'},
	Braille: true,
	Halves:  true,
	Dot:     '●', Ring: '○', Check: '✓', Cross: '✗', Up: '↑', Down: '↓', Left: '←', Right: '→',
	Deg: '°', Bullet: '•', Mid: '·', Ellipsis: '…', Warn: '▲', Play: '▶', Tri: '▸',
	Lightning: 'ϟ',
}

var ConsoleGlyphs = Glyphs{
	Unicode: false,
	TL:      '╭', TR: '╮', BL: '╰', BR: '╯', H: '─', V: '│',
	HTL: '┏', HTR: '┓', HBL: '┗', HBR: '┛', HH: '━', HV: '┃',
	TeeL: '├', TeeR: '┤',
	Full:    '█',
	Quarter: []rune{' ', '░', '▒', '▒'},
	Shade:   []rune{' ', '░', '▒', '█'},
	Dot:     '●', Ring: '∙', Check: '√', Cross: 'x', Up: '↑', Down: '↓', Left: '←', Right: '→',
	Deg: '°', Bullet: '•', Mid: '·', Ellipsis: '…', Warn: '▲', Play: '▶', Tri: '›',
	Lightning: '!',
}

// ASCIIGlyphs is for terminals that can't do anything else (--ascii).
var ASCIIGlyphs = Glyphs{
	TL: '+', TR: '+', BL: '+', BR: '+', H: '-', V: '|',
	HTL: '#', HTR: '#', HBL: '#', HBR: '#', HH: '=', HV: '#',
	TeeL: '+', TeeR: '+',
	Full:    '#',
	Quarter: []rune{' ', '.', ':', '='},
	Shade:   []rune{' ', '.', ':', '#'},
	Dot:     '*', Ring: 'o', Check: 'v', Cross: 'x', Up: '^', Down: 'v', Left: '<', Right: '>',
	Deg: 'C', Bullet: '*', Mid: '.', Ellipsis: '~', Warn: '!', Play: '>', Tri: '>',
	Lightning: '!',
}
