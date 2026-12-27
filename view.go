package ktui

import (
	"strings"
	"unicode/utf8"
)

// View is a rectangle of a [Screen] with its own coordinates. Everything drawn
// through it is clipped to it. Views are plain values: create, copy, keep and
// discard them freely, but do not draw on one after the screen was resized.
// Drawing on the zero View does nothing.
//
// Layout works by cutting: the Cut methods slice a strip off a view and return
// it, leaving the remainder behind.
//
//	header := v.CutTop(1)
//	sidebar := v.CutLeft(24)
//	// v is now what is left for the main content
type View struct {
	W, H int

	x, y int
	base Style
	s    *Screen
}

// Sub returns the part of the w by h rectangle at x, y that lies within v.
func (v View) Sub(x, y, w, h int) View {
	if x < 0 {
		x, w = 0, w+x
	}
	if y < 0 {
		y, h = 0, h+y
	}
	x, y = min(x, v.W), min(y, v.H)
	v.x += x
	v.y += y
	v.W = max(min(w, v.W-x), 0)
	v.H = max(min(h, v.H-y), 0)
	return v
}

// CutTop removes the first n rows from v and returns them.
func (v *View) CutTop(n int) View {
	n = min(max(n, 0), v.H)
	cut := v.Sub(0, 0, v.W, n)
	*v = v.Sub(0, n, v.W, v.H-n)
	return cut
}

// CutBottom removes the last n rows from v and returns them.
func (v *View) CutBottom(n int) View {
	n = min(max(n, 0), v.H)
	cut := v.Sub(0, v.H-n, v.W, n)
	v.H -= n
	return cut
}

// CutLeft removes the first n columns from v and returns them.
func (v *View) CutLeft(n int) View {
	n = min(max(n, 0), v.W)
	cut := v.Sub(0, 0, n, v.H)
	*v = v.Sub(n, 0, v.W-n, v.H)
	return cut
}

// CutRight removes the last n columns from v and returns them.
func (v *View) CutRight(n int) View {
	n = min(max(n, 0), v.W)
	cut := v.Sub(v.W-n, 0, n, v.H)
	v.W -= n
	return cut
}

// Row returns the i-th of n rows of equal height that together fill v.
func (v View) Row(i, n int) View {
	n = max(n, 1)
	y := v.H * i / n
	return v.Sub(0, y, v.W, v.H*(i+1)/n-y)
}

// Col returns the i-th of n columns of equal width that together fill v.
func (v View) Col(i, n int) View {
	n = max(n, 1)
	x := v.W * i / n
	return v.Sub(x, 0, v.W*(i+1)/n-x, v.H)
}

// Inset returns v without a margin of dx columns and dy rows on each side.
func (v View) Inset(dx, dy int) View { return v.Sub(dx, dy, v.W-2*dx, v.H-2*dy) }

// Center returns a w by h view in the middle of v, for dialogs.
func (v View) Center(w, h int) View {
	w, h = min(w, v.W), min(h, v.H)
	return v.Sub((v.W-w)/2, (v.H-h)/2, w, h)
}

// Paint clears v to st and returns a view on which st is the default: whatever
// a style passed to it leaves unset is taken from st, attributes add up.
func (v View) Paint(st Style) View {
	v.base = v.mix(st)
	c := blank(v.base)
	for y := 0; y < v.H; y++ {
		row := v.over(y, 0, v.W)
		for x := range row {
			row[x] = c
		}
	}
	return v
}

// Set draws a single character.
func (v View) Set(x, y int, st Style, r rune) {
	if uint(x) < uint(v.W) && uint(y) < uint(v.H) && single(r) {
		v.over(y, x, x+1)[0] = cell{r, v.mix(st)}
		return
	}
	var b [utf8.UTFMax]byte
	v.Print(x, y, st, string(b[:utf8.EncodeRune(b[:], r)]))
}

// single reports whether r is visible, harmless and one column wide.
func single(r rune) bool {
	return r > ' ' && r < 0x7f || r >= 0xa0 && utf8.ValidRune(r) && !regional(r) && RuneWidth(r) == 1
}

// Print draws s on row y starting at column x, which may be negative, and
// returns the column after the last character drawn. Text outside of v is
// clipped.
//
// Any string is safe to print. Control characters and invalid UTF-8 never reach
// the terminal; a tab takes up four columns and a line feed one.
func (v View) Print(x, y int, st Style, s string) int {
	if uint(y) >= uint(v.H) || v.W == 0 {
		return x
	}
	st = v.mix(st)
	space := blank(st)
	at := (v.y+y)*v.s.W + v.x
	row := v.s.back[at : at+v.W]
	if x < 0 {
		s, x = clip(s, x)
	}
	for i := 0; i < len(s) && x < len(row); {
		if s[i] < utf8.RuneSelf && x >= 0 {
			// Fast path for runs of printable ASCII.
			n := asciiPrefix(s[i:min(len(s), i+len(row)-x)])
			if n > 0 && i+n < len(s) && s[i+n] >= utf8.RuneSelf {
				n-- // it might take a combining character
			}
			v.s.split(at+x, at+x+n)
			cells := row[x : x+n]
			for k := range cells {
				if c := s[i+k]; c == ' ' {
					cells[k] = space
				} else {
					cells[k] = cell{rune(c), st}
				}
			}
			i, x = i+n, x+n
			if i == len(s) || x == len(row) {
				break
			}
		}
		r, n, w := next(s[i:])
		if r == clusterLo {
			// A joiner at the end would take in the next cell.
			r = v.s.intern(strings.TrimRight(s[i:i+n], "\u200d"))
		}
		i += n
		if w == 0 {
			continue
		}
		if w > 2 { // a tab
			for end := x + w; x < end; x++ {
				if x >= 0 && x < len(row) {
					v.s.split(at+x, at+x+1)
					row[x] = space
				}
			}
			continue
		}
		if x+w > 0 {
			lo, hi := max(x, 0), min(x+w, len(row))
			v.s.split(at+lo, at+hi)
			switch {
			case hi-lo < w: // half of a wide character is clipped
				row[lo] = space
			case r == ' ':
				row[x] = space
			default:
				row[x] = cell{r, st}
				if w == 2 {
					row[x+1] = cell{tail, st}
					v.s.wide = true
				}
			}
		}
		x += w
	}
	return x
}

// clip returns what is left of s, and where it begins, without the characters that
// are to the left of column 0.
func clip(s string, x int) (string, int) {
	i := 0
	for i < len(s) && x < 0 {
		n := asciiPrefix(s[i:min(len(s), i-max(x, -len(s)))])
		if n > 0 && i+n < len(s) && s[i+n] >= utf8.RuneSelf {
			n-- // it might take a combining character
		}
		w := n
		if n == 0 {
			_, n, w = next(s[i:])
		}
		if x+w > 0 {
			break
		}
		i, x = i+n, x+w
	}
	return s[i:], x
}

// asciiPrefix returns how many printable ASCII characters s starts with.
func asciiPrefix(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i]-0x20 >= 0x5f {
			return i
		}
	}
	return len(s)
}

// PrintFit is like Print, but if s does not fit it ends in an ellipsis.
func (v View) PrintFit(x, y int, st Style, s string) int {
	end := v.Print(x, y, st, s)
	if end < v.W || x >= v.W || offset(s, v.W-x) == len(s) {
		return end
	}
	v.Set(v.W-1, y, st, '…')
	return end
}

// PrintRight draws s so that it ends at the right edge of row y.
func (v View) PrintRight(y int, st Style, s string) { v.Print(v.W-Width(s), y, st, s) }

// PrintCenter draws s in the middle of row y.
func (v View) PrintCenter(y int, st Style, s string) { v.Print((v.W-Width(s))/2, y, st, s) }

// Text draws s word-wrapped to the width of v, leaving out the first skip
// lines. It returns the total number of lines s takes up, as by [Wrap].
func (v View) Text(st Style, s string, skip int) int {
	n := 0
	for line := ""; ; n++ {
		line, s = Wrap(s, v.W)
		if y := n - skip; y >= 0 && y < v.H {
			v.Print(0, y, st, line)
		}
		if s == "" {
			return n + 1
		}
	}
}

// Border holds the characters of a box: horizontal and vertical line, then the
// top left, top right, bottom left and bottom right corners. Characters that are not
// one column wide are left blank.
type Border [6]rune

var (
	Rounded = Border{'─', '│', '╭', '╮', '╰', '╯'}
	Square  = Border{'─', '│', '┌', '┐', '└', '┘'}
	Double  = Border{'═', '║', '╔', '╗', '╚', '╝'}
	Heavy   = Border{'━', '┃', '┏', '┓', '┗', '┛'}
	ASCII   = Border{'-', '|', '+', '+', '+', '+'}
)

// Box draws a border along the edge of v with a title in it, and returns the
// view inside.
func (v View) Box(b Border, st Style, title string) View {
	if v.W < 2 || v.H < 2 {
		return View{}
	}
	for i := range b {
		if !single(b[i]) {
			b[i] = 0
		}
	}
	mixed := v.mix(st)
	r, bot := v.W-1, v.H-1
	for y := 0; y <= bot; y += bot {
		row := v.over(y, 0, v.W)
		for x := range row {
			row[x] = cell{b[0], mixed}
		}
		k := 2 + y/bot*2
		row[0].r, row[r].r = b[k], b[k+1]
	}
	for y := 1; y < bot; y++ {
		v.over(y, 0, 1)[0] = cell{b[1], mixed}
		v.over(y, r, r+1)[0] = cell{b[1], mixed}
	}
	if title != "" && v.W > 4 {
		t := v.Sub(2, 0, min(Width(title)+2, v.W-4), 1)
		t.Set(0, 0, st, ' ')
		t.Print(1, 0, st, title)
		t.Set(t.W-1, 0, st, ' ')
	}
	return v.Inset(1, 1)
}

// Cursor shows the terminal cursor at x, y. It is hidden in frames that do not
// call Cursor.
func (v View) Cursor(x, y int) {
	if uint(x) < uint(v.W) && uint(y) < uint(v.H) {
		v.s.curX, v.s.curY = v.x+x, v.y+y
	}
}

// Hit reports whether a mouse event happened inside v, and where.
func (v View) Hit(ev Event) (x, y int, ok bool) {
	x, y = ev.X-v.x, ev.Y-v.y
	return x, y, ev.Kind == EventMouse && uint(x) < uint(v.W) && uint(y) < uint(v.H)
}

// mix fills in what st leaves unset from the painted style.
func (v View) mix(st Style) Style {
	if st.Fg == 0 {
		st.Fg = v.base.Fg
	}
	if st.Bg == 0 {
		st.Bg = v.base.Bg
	}
	st.Attr = (st.Attr | v.base.Attr) & allAttrs
	return st
}

// over returns cells [x0, x1) of row y, all of which must be overwritten.
func (v View) over(y, x0, x1 int) []cell {
	i := (v.y+y)*v.s.W + v.x
	v.s.split(i+x0, i+x1)
	return v.s.back[i+x0 : i+x1]
}
