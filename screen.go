package ktui

import (
	"strings"
	"unicode/utf8"
)

// Color is a packed terminal colour. The zero value means "inherit": the
// colour of the enclosing [View.Paint], or the terminal default.
type Color uint32

const (
	colorIndex Color = 1 << 24
	colorRGB   Color = 2 << 24
)

// The 16 ANSI colours, rendered using the user's terminal theme.
const (
	Black Color = colorIndex + iota
	Red
	Green
	Yellow
	Blue
	Magenta
	Cyan
	White
	Gray
	BrightRed
	BrightGreen
	BrightYellow
	BrightBlue
	BrightMagenta
	BrightCyan
	BrightWhite
)

// Index returns entry i of the xterm 256-colour palette.
func Index(i uint8) Color { return colorIndex | Color(i) }

// RGB returns a 24-bit colour written as 0xRRGGBB. It is downsampled on
// terminals that cannot display it.
func RGB(rgb uint32) Color { return colorRGB | Color(rgb&0xffffff) }

// Attr is a set of text attributes.
type Attr uint32

const (
	Bold Attr = 1 << iota
	Dim
	Italic
	Underline
	Blink
	Reverse
	Strike

	allAttrs Attr = 1<<iota - 1
)

// Style is how a cell looks. The zero value is plain text.
type Style struct {
	Fg, Bg Color
	Attr   Attr
}

// cell is one character position: 16 bytes, no padding, no pointers. That
// keeps the buffers invisible to the garbage collector and lets rows be
// compared and cleared with the runtime's vectorised memequal and memclr.
type cell struct {
	r rune // 0 is a blank; see below for other special values
	Style
}

const (
	tail      rune = -1               // right half of the wide cell before it
	unknown   rune = -2               // front buffer only: contents not known
	clusterLo rune = utf8.MaxRune + 1 // clusterLo+i is Screen.clusters[i]
)

// blank returns the canonical space cell for st. Properties that cannot be seen
// on a space are dropped so that they never cause output.
func blank(st Style) cell {
	if st.Attr&(Underline|Reverse|Strike) == 0 {
		st.Fg, st.Attr = 0, 0
	}
	return cell{0, st}
}

// Colors is a terminal's colour capability.
type Colors uint8

const (
	TrueColor Colors = iota
	Colors256
	Colors16
	NoColor
)

// CursorShape is what the terminal cursor looks like.
type CursorShape uint8

const (
	CursorDefault CursorShape = iota // as configured by the user
	CursorBlinkingBlock
	CursorBlock
	CursorBlinkingUnderline
	CursorUnderline
	CursorBlinkingBar
	CursorBar
)

// Screen is a double-buffered grid of cells. Draw into it through a [View];
// [Screen.Render] then produces the bytes that take a terminal from the
// previous frame to the new one.
//
// A Screen does no I/O, so it is also what you use to test and benchmark user
// interfaces. Programs normally use the one embedded in [Term].
type Screen struct {
	W, H   int
	Colors Colors
	Cursor CursorShape

	back, front []cell
	wide        bool // back may contain wide cells

	clusters []string // interned multi-rune grapheme clusters
	ids      map[string]rune
	most     int // of these before cleaning up

	repaint        bool // erase the terminal before the next frame
	curX, curY     int  // cursor wanted for this frame, curY < 0 is hidden
	shownX, shownY int  // cursor as the terminal shows it
	shape          CursorShape

	style  Style // current terminal pen
	cx, cy int   // current terminal write position, -1 is unknown
	drawn  int   // columns before this need no repair, though the character before them was drawn
}

// NewScreen returns a blank screen of the given size.
func NewScreen(w, h int) *Screen {
	s := &Screen{}
	s.Resize(w, h)
	return s
}

// Resize changes the dimensions, blanks the screen and schedules a full repaint.
func (s *Screen) Resize(w, h int) {
	s.W, s.H = max(w, 0), max(h, 0)
	if n := s.W * s.H; n <= cap(s.back) && n <= cap(s.front) {
		s.back, s.front = s.back[:n], s.front[:n]
	} else {
		s.back, s.front = make([]cell, n), make([]cell, n)
	}
	clear(s.front) // it may hold cluster ids from before the table was cleaned up
	s.Clear()
	s.Repaint()
}

// Repaint makes the next Render redraw everything, for when something else has
// written to the terminal.
func (s *Screen) Repaint() {
	s.repaint = true
	s.shownX, s.shownY = 0, 0
}

// Clear blanks the drawing buffer and hides the cursor, ready for a new frame.
func (s *Screen) Clear() {
	clear(s.back)
	s.wide = false
	s.curY = -1
	if len(s.clusters) > max(s.most, 4096) {
		// Bound the intern table by keeping only what the terminal shows.
		old := s.clusters
		s.clusters, s.ids = nil, nil
		for i, c := range s.front {
			if c.r >= clusterLo {
				s.front[i].r = s.intern(old[c.r-clusterLo])
			}
		}
		s.most = 2 * len(s.clusters)
	}
}

// View returns a view of the whole screen.
func (s *Screen) View() View { return View{W: s.W, H: s.H, s: s} }

// String returns the text drawn so far, one line per row without trailing
// blanks. It is meant for snapshot tests.
func (s *Screen) String() string {
	var b strings.Builder
	for y := 0; y < s.H; y++ {
		gap := 0
		for _, c := range s.back[y*s.W : (y+1)*s.W] {
			switch {
			case c.r == 0:
				gap++
				continue
			case c.r == tail:
				continue
			}
			for ; gap > 0; gap-- {
				b.WriteByte(' ')
			}
			if c.r >= clusterLo {
				b.WriteString(s.clusters[c.r-clusterLo])
			} else {
				b.WriteRune(c.r)
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func (s *Screen) intern(g string) rune {
	if id, ok := s.ids[g]; ok {
		return id
	}
	if s.ids == nil {
		s.ids = make(map[string]rune)
	}
	own := strings.Clone(g) // not g, or else the compiler would allocate each string that is printed
	id := clusterLo + rune(len(s.clusters))
	s.clusters = append(s.clusters, own)
	s.ids[own] = id
	return id
}

// split prepares cells [i, j) of one row for overwriting by blanking the other
// half of any wide cell that straddles either edge.
func (s *Screen) split(i, j int) {
	if !s.wide || i >= j {
		return
	}
	if s.back[i].r == tail {
		s.back[i-1].r = 0
	}
	if j < len(s.back) && s.back[j].r == tail {
		s.back[j].r = 0
	}
}
