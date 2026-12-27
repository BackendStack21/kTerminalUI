package ktui

import (
	"unicode/utf8"
	"unsafe"
)

// Render appends to out the escape sequences that turn the previously rendered
// frame into the current one, and returns the extended slice. Nothing is
// appended if nothing changed. It does not allocate if out has room.
func (s *Screen) Render(out []byte) []byte {
	if s.curY >= 0 && s.shape != s.Cursor {
		s.shape = s.Cursor
		out = append(appendInt(append(out, "\x1b["...), int(s.shape)), " q"...)
	}
	start := len(out)
	// Synchronized output: supporting terminals apply the frame atomically,
	// the others ignore the request.
	out = append(out, "\x1b[?2026h"...)
	if s.shownY >= 0 {
		out = append(out, "\x1b[?25l"...)
	}
	body := len(out)

	if s.repaint {
		s.repaint = false
		out = append(out, "\x1b[0m\x1b[H\x1b[2J"...)
		s.style, s.cx, s.cy = Style{}, 0, 0
		clear(s.front)
	}
	tries := 8 // to find out what moved, or else it takes too long
	for y := 0; y < s.H; y++ {
		b, f := s.rows(y)
		if equal(b, f) {
			continue
		}
		if tries > 0 {
			// Changing neighbours suggest that something has moved.
			if b1, f1 := s.rows(min(y+1, s.H-1)); !equal(b1, f1) {
				tries--
				if out = s.scroll(out, y); equal(b, f) {
					continue
				}
			}
		}
		out = s.renderRow(out, y, b, f)
		copy(f, b)
	}

	if len(out) == body {
		out = out[:start]
		if s.curY < 0 && s.shownY < 0 || s.curY == s.shownY && s.curX == s.shownX {
			return out
		}
		if s.curY < 0 {
			s.shownY = -1
			return append(out, "\x1b[?25l"...)
		}
		out = s.move(out, s.curX, s.curY)
		if s.shownY < 0 {
			out = append(out, "\x1b[?25h"...)
		}
		s.shownX, s.shownY = s.curX, s.curY
		return out
	}
	if s.curY >= 0 {
		out = s.move(out, s.curX, s.curY)
		out = append(out, "\x1b[?25h"...)
	}
	s.shownX, s.shownY = s.curX, s.curY
	return append(out, "\x1b[?2026l"...)
}

// rows returns row y of the back and front buffers.
func (s *Screen) rows(y int) (b, f []cell) {
	i := y * s.W
	return s.back[i : i+s.W], s.front[i : i+s.W]
}

// scroll looks for a block of rows from y on that has moved up or down since the
// last frame, and if there is one makes the terminal move it, which takes a few
// bytes instead of redrawing it all.
func (s *Screen) scroll(out []byte, y int) []byte {
	// Look for one row of the new frame in the old one: the first, from the
	// second changed one on, that is not just background.
	probe := y + 1
	for probe < s.H {
		if b, _ := s.rows(probe); b[0] != b[len(b)/2] || b[0] != b[len(b)/4] {
			break
		}
		probe++
	}
	if probe >= s.H {
		return out
	}
	p, _ := s.rows(probe)
	lo, hi, by, best := 0, 0, 0, 2 // rows to be gained for it to be worthwhile
	for from := y; from < s.H; from++ {
		if _, f := s.rows(from); from == probe || !equal(p, f) {
			continue
		}
		// Rows [a, b) of the new frame are rows [a+d, b+d) of the old one.
		d := from - probe
		a, b := probe, probe+1
		for a > y && a+d > y && s.moved(a-1, d) {
			a--
		}
		for b < s.H && b+d < s.H && s.moved(b, d) {
			b++
		}
		gain := -max(d, -d)
		for i := a; i < b; i++ {
			if n, o := s.rows(i); !equal(n, o) {
				gain++
			}
		}
		if gain > best {
			lo, hi, by, best = min(a, a+d), max(b, b+d), d, gain
		}
	}
	if by == 0 {
		return out
	}
	out = s.pen(out, Style{}) // rows scrolled in take on the current background
	out = append(out, "\x1b["...)
	out = append(appendInt(out, lo+1), ';')
	out = append(appendInt(out, hi), 'r')
	s.cx, s.cy = 0, 0
	// Within margins, deleting or inserting lines at the top is the same as
	// scrolling, for which the Linux console has no sequences.
	out = append(s.move(out, 0, lo), "\x1b["...)
	region := s.front[lo*s.W : hi*s.W]
	if n := by * s.W; n > 0 {
		out = append(appendInt(out, by), 'M')
		copy(region, region[n:])
		clear(region[len(region)-n:])
	} else {
		out = append(appendInt(out, -by), 'L')
		copy(region[-n:], region)
		clear(region[:-n])
	}
	s.cx, s.cy = 0, 0
	return append(out, "\x1b[r"...)
}

// moved reports whether row y of the new frame is row y+d of the old one.
func (s *Screen) moved(y, d int) bool {
	b, _ := s.rows(y)
	_, f := s.rows(y + d)
	return equal(b, f)
}

// equal reports whether two rows are identical. Converting to string without
// copying gets us memequal, some ten times faster than comparing cell by cell.
func equal(a, b []cell) bool {
	if len(a) == 0 {
		return true
	}
	n := len(a) * int(unsafe.Sizeof(a[0]))
	return unsafe.String((*byte)(unsafe.Pointer(&a[0])), n) ==
		unsafe.String((*byte)(unsafe.Pointer(&b[0])), n)
}

func (s *Screen) renderRow(out []byte, y int, b, f []cell) []byte {
	end := len(b) // everything from here on is blank in the new frame
	for end > 0 && b[end-1] == (cell{}) {
		end--
	}
	s.drawn = 0
	for x := 0; x < len(b); {
		c := b[x]
		// A flag is drawn again after a change, since tmux 3.4 may have drawn an emoji
		// that it finds wide over it.
		if c == f[x] && (c.r < clusterLo || x == 0 || x < s.drawn || f[x-1] == b[x-1] || !s.flag(c.r)) {
			x++
			continue
		}
		if d := x - s.cx; s.cy == y && s.cx >= 0 && d > 0 && d <= 4 && s.plain(b[s.cx:x]) {
			// Rewriting a few unchanged cells is shorter than skipping them.
			for _, g := range b[s.cx:x] {
				out = append(out, byte(max(g.r, ' ')))
			}
			s.cx = x
		}
		if c.r >= utf8.RuneSelf && x > 0 {
			if s.cx == x && s.cy == y && !settled(c.r) {
				// Some marks have a cell of their own here, but join the character
				// before them on other terminals, unless the cursor was moved.
				s.cx = -1
			}
			if s.flag(c.r) && (b[x-1].r < 0 || b[x-1].r >= utf8.RuneSelf) {
				out, x = s.flags(out, x, y, b, f)
				continue
			}
		}
		if f[x].r >= clusterLo && x > 0 && s.flag(f[x].r) {
			i := x - 1
			if b[i].r == tail {
				i--
			}
			if b[i].r >= clusterLo && f[i].r != unknown {
				f[i].r = unknown // it may have been drawn without its marks, because of the flag
				x = i
				continue
			}
		}
		out = s.move(out, x, y)
		out = s.pen(out, c.Style)
		if f[x].r >= clusterLo && x+3 < len(b) && s.flag(f[x+2].r) {
			// tmux 3.4 may have taken the first half of the flag for the second
			// half of an emoji. Then writing there erases what is before it.
			out = append(out, "\x1b[4X"...)
			for i := x; i < x+4; i++ {
				f[i].r = unknown
			}
		}
		if x >= end && len(b)-x > 3 {
			return append(out, "\x1b[K"...)
		}
		n, sure, extra := 1, true, 1
		if x+1 < len(b) && b[x+1].r == tail {
			n = 2
		}
		if c.r >= utf8.RuneSelf {
			if sure = settled(c.r); !sure && n == 2 {
				// If the terminal finds it narrow, whatever is in the
				// second cell would stay. If that is the first half of a
				// wide character, do not leave tmux with the other half,
				// or writing there erases this one, too.
				if x+2 < len(b) && f[x+2].r == tail {
					out = append(out, "\x1b[3X"...)
				} else {
					out = append(out, "\x1b[2X"...)
				}
			} else if !sure && x+1 == len(b) {
				out = append(out, "\x1b[X"...) // it is not drawn if it is found to be wide
			}
		}
		switch {
		case c.r <= 0:
			out = append(out, ' ')
		case c.r < utf8.RuneSelf:
			out = append(out, byte(c.r))
		case c.r < clusterLo:
			out = utf8.AppendRune(out, c.r)
		default:
			g := s.clusters[c.r-clusterLo]
			extra = max(apart(g)-n, 1)
			r, first := utf8.DecodeRuneInString(g)
			if x+n < s.drawn && RuneWidth(r) == 1 && (n == 2 || !flat(g)) {
				// What makes it wide would damage the flag after it in tmux 3.4,
				// and so would marks where they are not known.
				g = g[:first]
			}
			if x+n == len(b) && !pictographic(r) {
				// Without auto-wrap the cursor stays on the last column, and
				// some terminals (tmux) then add combining characters to the
				// cell before it. But if the terminal finds the cluster too
				// wide, wrapping would be worse: do without the marks. Emoji
				// have to take their chances.
				if flat(g) {
					out = append(out, "\x1b[?7h"...)
					out = append(out, g...)
					out = append(out, "\x1b[?7l"...)
					break
				}
				g = g[:first]
			}
			out = append(out, g...)
		}
		x += n
		s.cx = x
		if !sure {
			// Do not rely on where the cursor is now, and repair the next
			// cells in case the terminal needs more of them for it.
			s.cx = -1
			for i := max(x, s.drawn); i < min(x+extra, len(b)); i++ {
				f[i].r = unknown
			}
		}
	}
	return out
}

// flags draws the flags around column x, and returns where to go on. tmux 3.4 joins
// flags to any character before them that is not ASCII. So draw them from right to left
// with a blank before each, and then have the character before them drawn again. Should a
// terminal take twice the space for flags, they cover each other, but nothing else.
func (s *Screen) flags(out []byte, x, y int, b, f []cell) (_ []byte, next int) {
	lo, hi := x, x+2
	for lo > 1 && s.flag(b[lo-2].r) {
		lo -= 2
	}
	for hi < len(b) && s.flag(b[hi].r) {
		hi += 2
	}
	next = lo
	if lo > 0 && (b[lo-1].r < 0 || b[lo-1].r >= utf8.RuneSelf) {
		if next--; b[next].r == tail {
			next--
		}
	}
	out = s.pen(s.move(out, next, y), Style{})
	for i := next; i < hi; i++ {
		out = append(out, ' ')
		f[i].r = unknown
	}
	for i := hi - 2; i >= lo; i -= 2 {
		s.cx = -1
		out = s.pen(s.move(out, i, y), b[i].Style)
		out = append(out, s.clusters[b[i].r-clusterLo]...)
	}
	s.cx = -1
	copy(f[lo:hi], b[lo:hi])
	for i := hi; i < min(hi+2, len(b)); i++ {
		f[i].r = unknown // some take twice the space for it
	}
	s.drawn = hi
	return out, next
}

func (s *Screen) flag(r rune) bool {
	if r < clusterLo {
		return false
	}
	c, _ := utf8.DecodeRuneInString(s.clusters[r-clusterLo])
	return regional(c)
}

// settled reports whether all terminals can be expected to agree on the width of
// r. They do not for emoji, for symbols some of which became wide in recent
// versions of Unicode, for scripts with complex shaping, and for clusters.
func settled(r rune) bool {
	switch {
	case r < 0x600:
		return r != 0xad // soft hyphen
	case r < 0x606, r == 0x6dd, r == 0x6de, r == 0x70f, r == 0x8e2, // Arabic and Syriac signs that enclose others
		r >= 0x2ff0 && r < 0x3000, r >= 0x302a && r < 0x3030, r >= 0x31bb && r < 0x31f0, r >= 0x3248 && r < 0x3250,
		r == 0x2e9a, r >= 0x2ef4 && r < 0x2f00, r >= 0x2fd6 && r < 0x2ff0, r == 0x3097, r == 0x3098,
		r >= 0x3100 && r < 0x3105, r == 0x3130, r == 0x318f, r == 0x321f, // not assigned
		r == 0xff9e, r == 0xff9f: // halfwidth voicing marks
		return false
	}
	return r < 0x900 || r >= 0x1e00 && r < 0x2190 || r >= 0x2500 && r < 0x25a0 || r >= 0x2800 && r < 0x2900 ||
		r >= 0x2e80 && r < 0xa000 && r != 0x303f && (r < 0x4dc0 || r >= 0x4e00) || r >= 0xac00 && r < 0xd7a4 || r >= 0xff00 && r < 0xfff0
}

// known reports whether all terminals can be expected to know that r is a mark that
// takes no space. They give those of later versions of Unicode a column.
func known(r rune) bool {
	switch r {
	case 0x7fd, 0x9fe, 0xb55, 0xc04, 0xc3c, 0xd00, 0xd81, 0xeba, 0xece, 0x180f, 0xa69e, 0xa8ff:
		return false
	}
	return r < 0x870 || r >= 0x900 && r < 0x1ab0 && (r < 0xafa || r > 0xaff) || r >= 0x1b00 && r < 0x1df6 ||
		r >= 0x1dfc && r < 0xd7b0 || r >= 0xfe00 && r < 0x10000
}

// flat reports whether all terminals can be expected to find a cluster of marks as wide
// as we do.
func flat(g string) bool {
	for i, r := range g {
		if i == 0 && r&^7 == 0x3248 || i > 0 && (RuneWidth(r) != 0 || !known(r)) { // numbers in black squares
			return false
		}
	}
	return true
}

// apart returns the width of a cluster on terminals that do not know that the emoji
// or the marks that it is made of belong together.
func apart(g string) (w int) {
	last := 0
	for _, r := range g {
		n := RuneWidth(r)
		if regional(r) || r == 0xfe0f && last == 1 || n == 0 && !known(r) || n == 1 && !settled(r) {
			w++ // some take two columns for these
		}
		w, last = w+n, n
	}
	return w
}

// plain reports whether cells are all ASCII in the current pen.
func (s *Screen) plain(cells []cell) bool {
	for _, c := range cells {
		if c.Style != s.style || uint32(c.r) >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func (s *Screen) move(out []byte, x, y int) []byte {
	switch {
	case s.cx == x && s.cy == y:
		return out
	case s.cy == y && s.cx >= 0 && x > s.cx:
		out = append(out, "\x1b["...)
		if x > s.cx+1 {
			out = appendInt(out, x-s.cx)
		}
		out = append(out, 'C')
	case x == 0 && y == s.cy+1:
		out = append(out, "\r\n"...)
	default:
		out = append(out, "\x1b["...)
		out = appendInt(out, y+1)
		if x > 0 {
			out = append(out, ';')
			out = appendInt(out, x+1)
		}
		out = append(out, 'H')
	}
	s.cx, s.cy = x, y
	return out
}

// pen switches the terminal's current style to st.
func (s *Screen) pen(out []byte, st Style) []byte {
	cur := s.style
	if st == cur {
		return out
	}
	s.style = st
	if s.Colors == NoColor {
		st.Fg, st.Bg, cur.Fg, cur.Bg = 0, 0, 0, 0
		if st == cur {
			return out
		}
	}
	out = append(out, "\x1b["...)
	if cur.Attr&^st.Attr != 0 || st == (Style{}) {
		out = append(out, "0;"...)
		cur = Style{}
	}
	if on := st.Attr &^ cur.Attr; on != 0 {
		for i := 0; i < len("1234579"); i++ {
			if on&(1<<i) != 0 {
				out = append(out, "1234579"[i], ';')
			}
		}
	}
	if st.Fg != cur.Fg {
		out = s.color(out, st.Fg, 30)
	}
	if st.Bg != cur.Bg {
		out = s.color(out, st.Bg, 40)
	}
	out[len(out)-1] = 'm'
	return out
}

// color appends the SGR parameters selecting c, where base is 30 for the
// foreground and 40 for the background.
func (s *Screen) color(out []byte, c Color, base int) []byte {
	if c == 0 {
		return append(out, byte('0'+base/10), '9', ';')
	}
	rgb := c&^0xffffff == colorRGB
	if rgb && s.Colors == Colors256 {
		c, rgb = to256(c), false
	}
	if s.Colors == Colors16 && (rgb || c&0xff > 15) {
		c, rgb = to16(c), false
	}
	if rgb {
		out = append(out, byte('0'+base/10), '8', ';', '2', ';')
		out = append(appendInt(out, int(c>>16&0xff)), ';')
		out = append(appendInt(out, int(c>>8&0xff)), ';')
		return append(appendInt(out, int(c&0xff)), ';')
	}
	switch i := int(c & 0xff); {
	case i < 8:
		out = appendInt(out, base+i)
	case i < 16:
		out = appendInt(out, base+60+i-8)
	default:
		out = append(out, byte('0'+base/10), '8', ';', '5', ';')
		out = appendInt(out, i)
	}
	return append(out, ';')
}

// to256 maps a 24-bit colour to the nearest entry of the xterm colour cube or
// grey ramp.
func to256(c Color) Color {
	r, g, b := int(c>>16&0xff), int(c>>8&0xff), int(c&0xff)
	step := func(v int) int { // nearest of 0, 95, 135, 175, 215, 255
		if v < 48 {
			return 0
		}
		return max(1, (v-35)/40)
	}
	dist := func(x, y, z int) int { return (r-x)*(r-x) + (g-y)*(g-y) + (b-z)*(b-z) }
	ri, gi, bi := step(r), step(g), step(b)
	k := min(max(((r+g+b)/3-3)/10, 0), 23)
	if v := 8 + 10*k; dist(v, v, v) < dist(level(ri), level(gi), level(bi)) {
		return Index(uint8(232 + k))
	}
	return Index(uint8(16 + 36*ri + 6*gi + bi))
}

// level returns a component of the colours 16 to 231.
func level(i int) int {
	if i == 0 {
		return 0
	}
	return 55 + 40*i
}

// toRGB returns an approximation of an indexed colour.
func toRGB(c Color) Color {
	if c&^0xffffff != colorIndex {
		return c
	}
	i := c & 0xff
	switch {
	case i >= 232:
		return RGB(uint32(8+10*(i-232)) * 0x010101)
	case i >= 16:
		i := int(i - 16)
		return RGB(uint32(level(i/36)<<16 | level(i/6%6)<<8 | level(i%6)))
	case i == 7:
		return RGB(0xe5e5e5)
	case i == 8:
		return RGB(0x7f7f7f)
	}
	on := Color(0xcd)
	if i > 8 {
		on = 0xff
	}
	return RGB(uint32((i&1<<16 | i>>1&1<<8 | i>>2&1) * on))
}

// to16 maps a colour outside the 16 ANSI ones to one of them.
func to16(c Color) Color {
	c = toRGB(c)
	r, g, b := c>>16&0xff, c>>8&0xff, c&0xff
	hi := max(r, g, b)
	if hi < 48 {
		return Black
	}
	var i Color // channels within half of the strongest one count as lit
	if r > hi/2 {
		i |= 1
	}
	if g > hi/2 {
		i |= 2
	}
	if b > hi/2 {
		i |= 4
	}
	switch {
	case i == 7 && hi < 160:
		return Gray
	case hi >= 224:
		return BrightWhite - 7 + i
	}
	return Black + i
}

func appendInt(out []byte, n int) []byte {
	if n >= 10 {
		if n >= 100 {
			out = appendInt(out, n/100)
			n %= 100
			out = append(out, byte('0'+n/10))
			n %= 10
			return append(out, byte('0'+n))
		}
		out = append(out, byte('0'+n/10))
		n %= 10
	}
	return append(out, byte('0'+n))
}
