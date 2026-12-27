package ktui

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// wideRunes lists the code points that occupy two columns: East Asian Width W and F
// in Unicode 17, with runs merged across unassigned code points.
var wideRunes = [...][2]rune{
	{0x1100, 0x115f}, {0x231a, 0x231b}, {0x2329, 0x232a}, {0x23e9, 0x23ec}, {0x23f0, 0x23f0}, {0x23f3, 0x23f3},
	{0x25fd, 0x25fe}, {0x2614, 0x2615}, {0x2630, 0x2637}, {0x2648, 0x2653}, {0x267f, 0x267f}, {0x268a, 0x268f},
	{0x2693, 0x2693}, {0x26a1, 0x26a1}, {0x26aa, 0x26ab}, {0x26bd, 0x26be}, {0x26c4, 0x26c5}, {0x26ce, 0x26ce},
	{0x26d4, 0x26d4}, {0x26ea, 0x26ea}, {0x26f2, 0x26f3}, {0x26f5, 0x26f5}, {0x26fa, 0x26fa}, {0x26fd, 0x26fd},
	{0x2705, 0x2705}, {0x270a, 0x270b}, {0x2728, 0x2728}, {0x274c, 0x274c}, {0x274e, 0x274e}, {0x2753, 0x2755},
	{0x2757, 0x2757}, {0x2795, 0x2797}, {0x27b0, 0x27b0}, {0x27bf, 0x27bf}, {0x2b1b, 0x2b1c}, {0x2b50, 0x2b50},
	{0x2b55, 0x2b55}, {0x2e80, 0x303e}, {0x3041, 0x3247}, {0x3250, 0xa4c6}, {0xa960, 0xa97c}, {0xac00, 0xd7a3},
	{0xf900, 0xfaff}, {0xfe10, 0xfe19}, {0xfe30, 0xfe6b}, {0xff01, 0xff60}, {0xffe0, 0xffe6}, {0x16fe0, 0x1b2fb},
	{0x1d300, 0x1d376}, {0x1f004, 0x1f004}, {0x1f0cf, 0x1f0cf}, {0x1f18e, 0x1f18e}, {0x1f191, 0x1f19a}, {0x1f200, 0x1f320},
	{0x1f32d, 0x1f335}, {0x1f337, 0x1f37c}, {0x1f37e, 0x1f393}, {0x1f3a0, 0x1f3ca}, {0x1f3cf, 0x1f3d3}, {0x1f3e0, 0x1f3f0},
	{0x1f3f4, 0x1f3f4}, {0x1f3f8, 0x1f43e}, {0x1f440, 0x1f440}, {0x1f442, 0x1f4fc}, {0x1f4ff, 0x1f53d}, {0x1f54b, 0x1f54e},
	{0x1f550, 0x1f567}, {0x1f57a, 0x1f57a}, {0x1f595, 0x1f596}, {0x1f5a4, 0x1f5a4}, {0x1f5fb, 0x1f64f}, {0x1f680, 0x1f6c5},
	{0x1f6cc, 0x1f6cc}, {0x1f6d0, 0x1f6d2}, {0x1f6d5, 0x1f6df}, {0x1f6eb, 0x1f6ec}, {0x1f6f4, 0x1f6fc}, {0x1f7e0, 0x1f7f0},
	{0x1f90c, 0x1f93a}, {0x1f93c, 0x1f945}, {0x1f947, 0x1f9ff}, {0x1fa70, 0x1faf8}, {0x20000, 0x3ffff},
}

// RuneWidth returns the number of columns r occupies on its own: 0, 1 or 2.
func RuneWidth(r rune) int {
	switch {
	case r < 0x300, r >= 0x2500 && r < 0x25fd:
		return 1
	case r >= 0x4e00 && r < 0xa000, r >= 0xac00 && r < 0xd7a4:
		return 2
	case joins(r), r == 0x2028, r == 0x2029, r == 0x2065, r == 0x3164, r == 0xffa0, r >= 0xe0000 && r <= 0xe0fff,
		// Two fillers, and format characters, such as those that change the direction
		// of text, except for the few that are visible.
		unicode.Is(unicode.Cf, r) && !unicode.Is(unicode.Prepended_Concatenation_Mark, r):
		return 0
	}
	lo, hi := 0, len(wideRunes)
	for lo < hi {
		if m := (lo + hi) / 2; r > wideRunes[m][1] {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo < len(wideRunes) && r >= wideRunes[lo][0] {
		return 2
	}
	return 1
}

// joins reports whether r takes no space of its own but belongs with the
// character before it.
func joins(r rune) bool {
	return r >= 0x300 && (r == 0x1171e || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) ||
		r == 0x200c || r == 0x200d || // joiners
		r >= 0x1160 && r <= 0x11ff || r >= 0xd7b0 && r <= 0xd7fb || // conjoining Hangul
		r >= 0xe0020 && r <= 0xe007f) // tags, as used by subdivision flags
}

// pictographic approximates the Extended_Pictographic property: runes that can
// take a skin tone or be joined into an emoji sequence.
func pictographic(r rune) bool {
	return r >= 0x1f000 && r < 0x20000 || r >= 0x2190 && r < 0x2e80
}

// emoji reports whether U+FE0F turns r into an emoji.
func emoji(r rune) bool {
	return pictographic(r) || r >= '0' && r <= '9' || strings.ContainsRune("#*©®‼⁉™ℹ〰〽㊗㊙", r)
}

func tone(r rune) bool { return r >= 0x1f3fb && r <= 0x1f3ff } // of skin

func regional(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }

const tabWidth = 4 // without tab stops, so that a tab is as wide anywhere

// Limits in bytes, to keep combining-mark abuse out of the terminal. In tmux 3.4 the first
// mark that does not fit in a cell of 21 bytes takes another one. Joined emoji may do that,
// since the renderer allows for it.
const (
	maxCluster = 64
	maxMarks   = 21
)

// next splits the first user-perceived character off s, which must not be
// empty. It returns its length in bytes and width in columns. If it is made of
// several runes r is clusterLo, otherwise r is what to display.
//
// This is where untrusted text is defused: control characters come out as a
// space or U+FFFD, and never as part of a cluster.
func next(s string) (r rune, n, w int) {
	r, n = utf8.DecodeRuneInString(s)
	if r < 0x20 || r >= 0x7f && r < 0xa0 {
		switch r {
		case '\t':
			return ' ', n, tabWidth
		case '\n':
			return ' ', n, 1
		case '\r': // of a CR LF
			return ' ', n, 0
		}
		return utf8.RuneError, n, 1
	}
	w = RuneWidth(r)
	if r >= 0x1f1e6 && (tone(r) || regional(r)) {
		// Without the other half, terminals join half of a flag or a skin tone to
		// what is next to it, which may belong to something else.
		if c, _ := utf8.DecodeRuneInString(s[n:]); tone(r) || !regional(c) {
			return utf8.RuneError, n, 1
		}
	}
	if n == len(s) || s[n] < utf8.RuneSelf || w == 0 || r == utf8.RuneError {
		return r, n, w
	}
	base, end, last := r, n, r
	for end < len(s) {
		c, m := utf8.DecodeRuneInString(s[end:])
		most := maxCluster
		switch {
		case c == 0xfe0f && (joins(last) || !emoji(base)):
			m = 0 // without effect, but tmux 3.4 has it take more space
		case joins(c):
			if c == 0xfe0f {
				w = 2 // emoji presentation selector
			}
			if c != 0x200d && c != 0xfe0f && c < 0xe0000 {
				most = maxMarks
			}
			if c == 0x200d && pictographic(base) {
				if p, k := utf8.DecodeRuneInString(s[end+m:]); pictographic(p) && !regional(p) && !tone(p) {
					c, m, w = p, m+k, max(w, RuneWidth(p))
				}
			}
		case tone(c) && pictographic(last) && !tone(last): // skin tone
			w = 2
		case end == n && regional(base) && regional(c): // flag
			w = 2
		default:
			m = 0
		}
		if m == 0 || end+m > most {
			break // marks left over have width 0 and are dropped by Print
		}
		end += m
		last = c
	}
	if end > n {
		r = clusterLo
	}
	return r, end, w
}

// Width returns the number of columns s occupies when printed.
func Width(s string) int {
	total := 0
	for i := 0; i < len(s); {
		if b := s[i]; b >= 0x20 && b < 0x7f && (i+1 == len(s) || s[i+1] < utf8.RuneSelf) {
			total++
			i++
			continue
		}
		_, n, w := next(s[i:])
		total += w
		i += n
	}
	return total
}

// Wrap splits off the part of s that fits on a line of w columns, preferring to
// break at spaces and between wide characters. Loop until rest is empty:
//
//	for line, rest := ktui.Wrap(s, w); ; line, rest = ktui.Wrap(rest, w) {
//		...
//		if rest == "" {
//			break
//		}
//	}
//
// This way a line break at the end does not begin another line.
func Wrap(s string, w int) (line, rest string) {
	end, resume := wrap(s, w)
	return s[:end], s[resume:]
}

// wrap returns where the first line of s ends and the next one starts.
func wrap(s string, w int) (end, resume int) {
	col, brk, after := 0, 0, 0
	for i := 0; i < len(s); {
		if s[i] == '\n' {
			return i, i + 1
		}
		_, n, cw := next(s[i:])
		if col+cw > w && cw > 0 && i > 0 {
			switch {
			case s[i] == ' ':
				return i, i + 1
			case after > 0:
				return brk, after
			}
			return i, i
		}
		if s[i] == ' ' {
			brk, after = i, i+1
		} else if cw == 2 {
			brk, after = i+n, i+n
		}
		col += cw
		i += n
	}
	return len(s), len(s)
}

// lines is a text split into lines for display. It is only recomputed when the
// text or the width changes, and then from the first difference on, so that
// appending to a long text is fast.
type lines struct {
	text   string
	width  int // to wrap at, 0 if long lines are left alone
	at     []span
	n      int // number of lines without the breaks added by wrapping
	widest int // width of the widest line, if they are left alone
}

type span struct {
	start, end int  // offsets into the text
	num        int  // which line of the text this belongs to
	first      bool // whether it is the beginning of that line
	width      int  // in columns, if lines are left alone
}

func (l *lines) layout(text string, width int) {
	i, keep, first := 0, 0, true
	if l.at != nil && l.width == width {
		if l.text == text {
			return
		}
		keep = l.find(commonPrefix(l.text, text))
		// Where a line was wrapped depends on what is on the next one, and a
		// character that was incomplete may be spread over several.
		for n := 0; n < utf8.UTFMax && !l.at[keep].first; n++ {
			keep--
		}
		i, l.n, first = l.at[keep].start, l.at[keep].num, l.at[keep].first
		if slices.ContainsFunc(l.at[keep:], func(s span) bool { return s.width == l.widest }) {
			l.widest = 0
			for _, s := range l.at[:keep] {
				l.widest = max(l.widest, s.width)
			}
		}
	} else {
		l.n, l.widest = 0, 0
	}
	l.text, l.width, l.at = text, width, l.at[:keep]
	for {
		end, resume := 0, 0
		if width > 0 {
			end, resume = wrap(text[i:], width)
		} else if end = strings.IndexByte(text[i:], '\n'); end < 0 {
			end, resume = len(text)-i, len(text)-i
		} else {
			resume = end + 1
		}
		s := span{start: i, end: i + end, num: l.n, first: first}
		if s.end > i && s.end < len(text) && text[s.end-1] == '\r' && text[s.end] == '\n' {
			s.end--
		}
		if width == 0 {
			s.width = Width(text[i:s.end])
			l.widest = max(l.widest, s.width)
		}
		l.at = append(l.at, s)
		if first = i+end < len(text) && text[i+end] == '\n'; first {
			l.n++
		} else if end == resume && i+end == len(text) {
			l.n++
			return
		} // else a space was dropped, which the cursor may be behind
		i += resume
	}
}

func commonPrefix(a, b string) int {
	const block = 4096
	i, n := 0, min(len(a), len(b))
	for i+block <= n && a[i:i+block] == b[i:i+block] {
		i += block
	}
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

// find returns the index of the line that offset pos is on.
func (l *lines) find(pos int) int {
	lo, hi := 0, len(l.at)
	for hi-lo > 1 {
		if m := (lo + hi) / 2; l.at[m].start <= pos {
			lo = m
		} else {
			hi = m
		}
	}
	return lo
}

// numbers cuts a gutter for line numbers off v, leaving at least a column.
func (l *lines) numbers(v *View) View {
	w := 2
	for n := l.n; n >= 10; n /= 10 {
		w++
	}
	return v.CutLeft(min(w, v.W-1))
}

func (s span) drawNumber(v View, y int) {
	if s.first {
		var b [20]byte
		t := appendInt(b[:0], s.num+1)
		for i, c := range t {
			v.Set(v.W-1-len(t)+i, y, Style{Attr: Dim}, rune(c))
		}
	}
}

// offset returns the length of the part of s that takes up the first col
// columns, for finding what was clicked on.
func offset(s string, col int) int {
	i := 0
	for i < len(s) {
		_, n, w := next(s[i:])
		if col -= w; col < 0 {
			break
		}
		i += n
	}
	return i
}

// overprint draws parts of l once more, in a different style. The text of l must
// have been drawn at column x of the first row, and the parts must be in order.
// Characters that are partly in one belong to it.
func (v View) overprint(x int, text string, l span, n int, part func(i int) (from, to int, st Style)) {
	at := l.start
	for i := 0; i < n; i++ {
		from, to, st := part(i)
		if from >= l.end || x >= v.W {
			break
		}
		if to = min(to, l.end); to <= max(from, at) {
			continue
		}
		for at < to && x < v.W {
			_, k, w := next(text[at:l.end])
			if at+k > from {
				v.Print(x, 0, st, text[at:at+k])
			}
			at, x = at+k, x+w
		}
	}
}
