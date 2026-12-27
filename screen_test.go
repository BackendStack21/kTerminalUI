package ktui

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// emulator is a small terminal that understands exactly what Render emits, and
// fails the test on anything else.
type emulator struct {
	t         testing.TB
	w, h      int
	text      []string // grapheme per cell, "" is the tail of a wide one
	style     []string // SGR state per cell
	x, y      int
	fg, bg    string
	attr      [10]bool
	curOn     bool
	syncDepth int
	lo, hi    int  // scrolling region
	old       bool // knows no emoji sequences and no recent version of Unicode
	apart     bool // draws the emoji of a sequence, and marks that it does not know, one after the other
	wrap      bool
}

func newEmulator(t testing.TB, w, h int) *emulator {
	e := &emulator{t: t, w: w, h: h, text: make([]string, w*h), style: make([]string, w*h), curOn: true, hi: h}
	for i := range e.text { // garbage that the first frame has to get rid of
		e.text[i], e.style[i] = "#", "garbage"
	}
	return e
}

func (e *emulator) pen() string {
	s := e.fg + "/" + e.bg + "/"
	for i, on := range e.attr {
		if on {
			s += fmt.Sprint(i)
		}
	}
	return s
}

// narrows reports whether an old terminal draws g in one column. This does not
// share code with what is tested.
func narrows(g string) bool {
	r, _ := utf8.DecodeRuneInString(g)
	return strings.ContainsRune(g, 0xfe0f) || r >= 0x2300 && r < 0x2e80 || r >= 0x4dc0 && r < 0x4e00 || r >= 0x1d300 && r < 0x1d380
}

// parts splits a sequence of emoji, and splits off marks of recent versions of Unicode.
func parts(g string) (list []string) {
	joined := false
	for _, r := range g {
		if r >= 0x1f000 && r < 0x20000 || list == nil || joined || r >= 0x1ab0 && r < 0x1b00 || r >= 0x113b8 && r < 0x113e8 {
			list = append(list, "")
		}
		list[len(list)-1] += string(r)
		joined = r == 0x200d
	}
	return list
}

func (e *emulator) put(g string, w int) {
	if p := parts(g); e.apart && len(p) > 1 {
		e.put(p[0], w)
		for _, g := range p[1:] {
			w := 1
			if r, _ := utf8.DecodeRuneInString(g); r >= 0x1f000 {
				w = 2
			}
			if e.x+w <= e.w { // others ignore it, too, when not wrapping
				e.put(g, w)
			} else if e.wrap {
				e.t.Fatalf("%q ends up in the next line", g)
			}
		}
		return
	}
	if e.old && narrows(g) {
		w = 1
	}
	if e.x+w > e.w || e.y >= e.h {
		e.t.Fatalf("printing %q at %d,%d outside of %dx%d", g, e.x, e.y, e.w, e.h)
	}
	i := e.y*e.w + e.x
	if e.text[i] == "" { // cuts a wide character in half
		e.text[i-1] = " "
	}
	if j := i + w; j < len(e.text) && e.text[j] == "" {
		e.text[j] = " "
		if e.apart {
			e.style[j] = "erased"
		}
	}
	e.text[i], e.style[i] = g, e.pen()
	if w == 2 {
		e.text[i+1], e.style[i+1] = "", e.pen()
	}
	e.x += w
}

func (e *emulator) write(out string) {
	for len(out) > 0 {
		switch {
		case strings.HasPrefix(out, "\x1b["):
			i := 2
			for out[i] < 0x40 {
				i++
			}
			e.csi(out[2:i], out[i])
			out = out[i+1:]
		case out[0] == '\r':
			e.x, out = 0, out[1:]
		case out[0] == '\n':
			e.y, out = e.y+1, out[1:]
		case out[0] < 0x20 || out[0] == 0x7f:
			e.t.Fatalf("control character %q", out[0])
		default:
			r, n, w := next(out)
			if raw, _ := utf8.DecodeRuneInString(out); w == 0 || r == ' ' && raw != ' ' ||
				raw < 0xa0 && raw >= 0x7f || unicode.Is(unicode.Bidi_Control, raw) || raw == 0x180e || raw >= 0xe0000 && raw < 0xe1000 || !utf8.ValidString(out[:n]) {
				e.t.Fatalf("stray %q", out[:n])
			}
			e.put(out[:n], w)
			out = out[n:]
		}
	}
	if e.syncDepth != 0 {
		e.t.Fatal("unbalanced synchronized output")
	}
}

func (e *emulator) csi(params string, final byte) {
	var p []int
	for _, f := range strings.Split(strings.TrimPrefix(params, "?"), ";") {
		n := 0
		fmt.Sscan(f, &n)
		p = append(p, n)
	}
	switch {
	case params == "?2026":
		e.syncDepth += map[byte]int{'h': 1, 'l': -1}[final]
	case params == "?7":
		e.wrap = final == 'h'
	case params == "?25":
		e.curOn = final == 'h'
	case final == 'H':
		e.y, e.x = max(p[0], 1)-1, 0
		if len(p) > 1 {
			e.x = max(p[1], 1) - 1
		}
	case final == 'C':
		e.x += max(p[0], 1)
	case final == 'J' && p[0] == 2:
		for i := range e.text {
			e.text[i], e.style[i] = " ", e.pen()
		}
	case final == 'r':
		e.x, e.y, e.lo, e.hi = 0, 0, 0, e.h
		if params != "" {
			e.lo, e.hi = p[0]-1, p[1]
		}
		if e.lo < 0 || e.lo >= e.hi || e.hi > e.h {
			e.t.Fatalf("bad region %q", params)
		}
	case final == 'M' || final == 'L':
		if e.y != e.lo || e.x != 0 {
			e.t.Fatalf("scrolling from %d,%d", e.x, e.y)
		}
		for ; p[0] > 0; p[0]-- {
			from, to, fill := (e.lo+1)*e.w, e.lo*e.w, (e.hi-1)*e.w
			if final == 'L' {
				from, to, fill = to, from, to
			}
			n := (e.hi - e.lo - 1) * e.w
			copy(e.text[to:to+n], e.text[from:from+n])
			copy(e.style[to:to+n], e.style[from:from+n])
			for i := fill; i < fill+e.w; i++ {
				e.text[i], e.style[i] = " ", e.pen()
			}
		}
	case final == 'X':
		for i := e.y*e.w + e.x; i < e.y*e.w+e.x+p[0]; i++ {
			if e.text[i] == "" && i == e.y*e.w+e.x {
				e.text[i-1] = " "
			}
			if i+1 < len(e.text) && e.text[i+1] == "" {
				e.text[i+1] = " "
			}
			e.text[i], e.style[i] = " ", e.pen()
		}
	case final == 'K' && params == "":
		if e.x >= e.w {
			e.t.Fatal("erase with pending wrap")
		}
		for i := e.y*e.w + e.x; i < (e.y+1)*e.w; i++ {
			e.text[i], e.style[i] = " ", e.pen()
		}
	case final == 'm':
		e.sgr(p)
	default:
		e.t.Fatalf("unknown sequence %q %q", params, final)
	}
}

func (e *emulator) sgr(p []int) {
	for i := 0; i < len(p); i++ {
		c := &e.fg
		if p[i] >= 40 && p[i] < 50 || p[i] >= 100 {
			c = &e.bg
		}
		switch n := p[i]; {
		case n == 0:
			e.fg, e.bg, e.attr = "", "", [10]bool{}
		case n < 10:
			e.attr[n] = true
		case n%10 == 9 && n < 50:
			*c = ""
		case n%10 == 8 && n < 50:
			k := map[int]int{2: 5, 5: 3}[p[i+1]]
			*c = fmt.Sprint(p[i+1 : i+k])
			i += k - 1
		default:
			*c = fmt.Sprint(n%10, n >= 90)
		}
	}
}

// check compares the emulator with what the screen should look like.
func (e *emulator) check(s *Screen) {
	e.t.Helper()
	ref := newEmulator(e.t, e.w, e.h)
	bare := func(i int) bool { // for a flag after it, it is drawn without what may make it wide
		c, next := s.back[i], i+1
		if next%e.w > 0 && s.back[next].r == tail {
			next++
		}
		if c.r < clusterLo || next%e.w <= i%e.w || !s.flag(s.back[next].r) {
			return false
		}
		g := s.clusters[c.r-clusterLo]
		r, n := utf8.DecodeRuneInString(g)
		return RuneWidth(r) == 1 && (next == i+2 || !flat(g)) && e.text[i] == g[:n]
	}
	for i, c := range s.back {
		ref.fg, ref.bg, ref.attr = "", "", [10]bool{}
		var sgr []byte
		s2 := Screen{Colors: s.Colors}
		if sgr = s2.pen(nil, c.Style); len(sgr) > 0 {
			ref.write(string(sgr))
		}
		if e.apart && i%e.w > 1 && (s.flag(c.r) && s.back[i-2].r >= clusterLo || i%e.w > 2 && s.flag(s.back[i-1].r) && s.back[i-3].r >= clusterLo) {
			continue // flags may be covered by a flag or emoji before them
		}
		want := " "
		switch {
		case c.r == tail:
			want = ""
			if e.old && narrows(e.text[i-1]) || bare(i-1) && e.text[i] == " " {
				want = " "
			}
		case c.r >= clusterLo:
			want = s.clusters[c.r-clusterLo]
			if e.apart {
				want = parts(want)[0]
			}
			if r, n := utf8.DecodeRuneInString(want); i%e.w+RuneWidth(r) == e.w && e.text[i] == want[:n] && !flat(want) {
				want = want[:n] // the marks are left out
			} else if bare(i) {
				want = want[:n]
			}
		case c.r > 0:
			want = string(c.r)
		}
		if e.text[i] != want || e.style[i] != ref.pen() {
			e.t.Fatalf("cell %d,%d is %q %s, want %q %s", i%e.w, i/e.w, e.text[i], e.style[i], want, ref.pen())
		}
	}
	if e.curOn != (s.curY >= 0) || e.curOn && (e.x != s.curX || e.y != s.curY) {
		e.t.Fatalf("cursor at %d,%d (%v), want %d,%d", e.x, e.y, e.curOn, s.curX, s.curY)
	}
}

var samples = []string{
	"hello", "a b  c", "世界", "é", "e\u0301x", "👩‍👩‍👧‍👦", "🇩🇪🇫🇷", "❤️", "👍🏽!", "\x1b[31mred", "\xff\xfe", "", "   ",
	"─│┌", "x\u202ey", "\u0301", "한국어", "ᄒ\u1161\u11ab", "a\tb\nc", "🏴\U000e0067\U000e0062\U000e007f", "\u009b1m", "1️⃣", "\x9b\u0301[31m",
	"☰ menu", "⚠️  disk", "䷀", "a\u061cb\u180e", "\U000e0001x\U0001d173",
	"x" + strings.Repeat("\u1ad0", 20), "y\U000113bbz",
}

func randomStyle(r *rand.Rand) Style {
	colors := []Color{0, 0, Red, BrightBlue, Index(200), RGB(0x123456), RGB(0xffffff)}
	return Style{colors[r.Intn(len(colors))], colors[r.Intn(len(colors))], Attr(r.Intn(128)&r.Intn(128) | r.Intn(2)<<9)}
}

// TestRender draws random frames and verifies that applying only the differences
// always leaves the terminal showing exactly the buffer.
func TestRender(t *testing.T) {
	for seed := int64(0); seed < 300; seed++ {
		r := rand.New(rand.NewSource(seed))
		w, h := 1+r.Intn(30), 1+r.Intn(8)
		s := NewScreen(w, h)
		s.Colors = Colors(r.Intn(4))
		e := newEmulator(t, w, h)
		e.old, e.apart = seed%3 == 0, seed%3 == 1
		for frame := 0; frame < 30; frame++ {
			if r.Intn(4) == 0 {
				s.Clear()
			}
			if r.Intn(20) == 0 {
				s.Repaint()
			}
			if r.Intn(2) == 0 {
				shift(s, r.Intn(h), r.Intn(h+1), r.Intn(7)-3)
			}
			for n := r.Intn(12); n > 0; n-- {
				v := s.View().Sub(r.Intn(w+4)-2, r.Intn(h+2)-1, r.Intn(w+4), r.Intn(h+2))
				x, y := r.Intn(w+4)-4, r.Intn(h+2)-1
				st := randomStyle(r)
				switch r.Intn(8) {
				case 0:
					v = v.Paint(st)
				case 1:
					b := Rounded
					b[r.Intn(6)] = []rune{'x', 0x1b, 0x9b, 0x110000, -1, '世', 0x301}[r.Intn(7)]
					v = v.Box(b, st, samples[r.Intn(len(samples))])
				case 2:
					v.Text(st, strings.Join(samples[:r.Intn(len(samples))], " "), r.Intn(3))
				case 3:
					v.Cursor(x, y)
				case 4:
					v.Set(x, y, st, []rune{'x', '界', ' ', '─', 7, 0x9b, 0xd800, 0x301, -5}[r.Intn(9)])
				default:
					v.Print(x, y, st, samples[r.Intn(len(samples))])
				}
			}
			out := s.Render(nil)
			e.write(string(out))
			checkBuffer(t, s)
			e.check(s)
			if again := s.Render(nil); len(again) != 0 {
				t.Fatalf("seed %d: rendering twice gives %q", seed, again)
			}
		}
	}
}

// TestHalves draws an emoji over the halves of two wide characters.
func TestHalves(t *testing.T) {
	s := NewScreen(9, 1)
	s.View().Print(0, 0, Style{}, "a世界b")
	s.Render(nil)
	s.Clear()
	s.View().Print(0, 0, Style{}, "ab⚠️ c")
	if got, want := string(s.Render(nil)), "\x1b[?2026h\x1b[1;2Hb\x1b[1;3H\x1b[3X⚠️\x1b[1;5H c\x1b[?2026l"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// shift moves rows [lo, hi) of what is drawn by d, to provoke scrolling.
func shift(s *Screen, lo, hi, d int) {
	if lo >= hi || max(d, -d) >= hi-lo {
		return
	}
	rows := s.back[lo*s.W : hi*s.W]
	if d > 0 {
		copy(rows, rows[d*s.W:])
	} else {
		copy(rows[-d*s.W:], rows)
	}
}

func TestScroll(t *testing.T) {
	const w, h = 40, 12
	s, e := NewScreen(w, h), newEmulator(t, w, h)
	var out []byte
	draw := func(top int) {
		s.Clear()
		v := s.View()
		v.CutTop(1).Print(0, 0, Style{Attr: Reverse}, fmt.Sprint("line ", top))
		v.CutBottom(1).Print(0, 0, Style{}, "footer")
		for y := 0; y < v.H; y++ {
			v.Print(0, y, Style{Bg: Blue}, fmt.Sprintf("%2d a rather long line of text", top+y))
		}
		out = s.Render(nil)
		e.write(string(out))
		e.check(s)
	}
	draw(10)
	for _, top := range []int{11, 14, 13, 8, 9} {
		draw(top)
		if len(out) > 230 {
			t.Errorf("scrolling to %d takes %d bytes: %q", top, len(out), out)
		}
	}
	draw(90)
}

func TestClusterTableIsBounded(t *testing.T) {
	s, e := NewScreen(40, 2), newEmulator(t, 40, 2)
	for i := rune(0); i < 20000; i++ {
		s.Clear()
		s.View().Print(0, 0, Style{}, string([]rune{'a' + i%26, 0x300 + i/26%60, 0x300 + i/1560}))
		out := s.Render(nil)
		if i%50 == 0 || len(s.clusters) < 3 {
			e.write(string(out))
			e.check(s)
		} else {
			e.write(string(out))
		}
	}
	if len(s.clusters) > 5000 || len(s.ids) > 5000 {
		t.Errorf("%d clusters", len(s.clusters))
	}
}

// TestClusterReuse shows a cluster in the very cell where the front buffer holds
// the same id from before the table was reset.
func TestClusterReuse(t *testing.T) {
	s, e := NewScreen(10, 1), newEmulator(t, 10, 1)
	s.View().Print(0, 0, Style{}, "a\u0301")
	for i := rune(0); i < 5000; i++ {
		s.View().Print(1, 0, Style{}, string([]rune{0x4e00 + i, 0x300}))
	}
	e.write(string(s.Render(nil)))
	s.Clear()
	s.View().Print(0, 0, Style{}, "b\u0301")
	e.write(string(s.Render(nil)))
	e.check(s)
}

func TestRenderIsMinimal(t *testing.T) {
	s := NewScreen(80, 24)
	v := s.View()
	v.Print(0, 0, Style{}, "count: 1")
	s.Render(nil)
	s.Clear()
	v.Print(0, 0, Style{}, "count: 2")
	if got, want := string(s.Render(nil)), "\x1b[?2026h\x1b[1;8H2\x1b[?2026l"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	s.Clear()
	if got, want := string(s.Render(nil)), "\x1b[?2026h\x1b[1H\x1b[K\x1b[?2026l"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestColorDepth(t *testing.T) {
	for _, tc := range []struct {
		depth Colors
		c     Color
		want  string
	}{
		{TrueColor, RGB(0xff8000), "\x1b[38;2;255;128;0m"},
		{TrueColor, Index(200), "\x1b[38;5;200m"},
		{TrueColor, BrightRed, "\x1b[91m"},
		{Colors256, RGB(0xff8700), "\x1b[38;5;208m"},
		{Colors256, RGB(0x808080), "\x1b[38;5;244m"},
		{Colors256, RGB(0xffffff), "\x1b[38;5;231m"},
		{Colors256, RGB(0x000000), "\x1b[38;5;16m"},
		{Colors16, RGB(0xff0000), "\x1b[91m"},
		{Colors16, RGB(0x008000), "\x1b[32m"},
		{Colors16, RGB(0x808080), "\x1b[90m"},
		{Colors16, Index(21), "\x1b[94m"},
		{NoColor, RGB(0xff0000), ""},
	} {
		s := Screen{Colors: tc.depth}
		if got := string(s.pen(nil, Style{Fg: tc.c})); got != tc.want {
			t.Errorf("%v %x: got %q, want %q", tc.depth, tc.c, got, tc.want)
		}
	}
}

func TestWidth(t *testing.T) {
	for s, want := range map[string]int{
		"": 0, "abc": 3, "世界": 4, "e\u0301": 1, "👩‍👩‍👧‍👦": 2, "🇩🇪": 2, "🇩🇪🇫🇷": 4, "👍🏽": 2, "❤️": 2, "❤": 1,
		"\x1b": 1, "\u202e": 0, "한": 2, "ᄒ\u1161\u11ab": 2, "ｶ": 1, "Ａ": 2, "a\u200db": 2, "1️⃣": 2,
		"Z" + strings.Repeat("\u0301", 1000): 1,
	} {
		if got := Width(s); got != want {
			t.Errorf("Width(%.20q) = %d, want %d", s, got, want)
		}
	}
}

func FuzzPrint(f *testing.F) {
	for _, s := range samples {
		f.Add(s, 0)
	}
	f.Fuzz(func(t *testing.T, str string, x int) {
		x %= 20
		s, e := NewScreen(12, 3), newEmulator(t, 12, 3)
		s.View().Print(x, 0, Style{}, str)
		s.View().Text(Style{}, str, 1)
		out := s.Render(nil)
		if !utf8.Valid(out) {
			t.Fatalf("invalid UTF-8: %q", out)
		}
		e.write(string(out))
		e.check(s)
	})
}

func TestWrap(t *testing.T) {
	for _, tc := range []struct {
		s    string
		w    int
		want string
	}{
		{"the quick brown fox", 10, "the quick|brown fox"},
		{"the quick brown fox", 9, "the quick|brown fox"},
		{"abcdefghij", 4, "abcd|efgh|ij"},
		{"a\n\nb", 10, "a||b"},
		{"世界世界", 5, "世界|世界"},
		{"hi 世界世界", 6, "hi 世|界世界"},
		{"世", 1, "世"},
		{"ab", 0, "a|b"},
		{"", 5, ""},
	} {
		var lines []string
		for line, rest := Wrap(tc.s, tc.w); ; line, rest = Wrap(rest, tc.w) {
			lines = append(lines, line)
			if rest == "" {
				break
			}
		}
		if got := strings.Join(lines, "|"); got != tc.want {
			t.Errorf("Wrap(%q, %d): got %q, want %q", tc.s, tc.w, got, tc.want)
		}
	}
}
