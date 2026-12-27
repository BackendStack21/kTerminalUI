package ktui

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// editor implements text editing for Input and TextArea.
type editor struct {
	text   string
	pos    int
	anchor int // the other end of the selection, or -1
	limit  int // in characters, 0 means none
}

// handle processes everything that does not depend on how the text is laid out.
func (e *editor) handle(ev Event) bool {
	if ev.Kind == EventPaste {
		e.insert(ev.Text)
		return true
	}
	to := -1
	if e.anchor == e.pos {
		e.anchor = -1 // nothing is selected
	}
	switch ev.Key &^ Shift {
	case KeyLeft, Ctrl | 'b':
		to = e.left()
		if e.anchor >= 0 && ev.Key&Shift == 0 {
			to = min(e.anchor, e.pos)
		}
	case KeyRight, Ctrl | 'f':
		to = e.right()
		if e.anchor >= 0 && ev.Key&Shift == 0 {
			to = max(e.anchor, e.pos)
		}
	case Ctrl | KeyLeft, Alt | KeyLeft, Alt | 'b':
		to = e.wordLeft()
	case Ctrl | KeyRight, Alt | KeyRight, Alt | 'f':
		to = e.wordRight()
	case KeyHome, Ctrl | 'a':
		to = e.lineStart()
	case KeyEnd, Ctrl | 'e':
		to = e.lineEnd()
	case Ctrl | KeyHome, Alt | '<':
		to = 0
	case Ctrl | KeyEnd, Alt | '>':
		to = len(e.text)
	}
	if to >= 0 {
		e.move(to, ev.Key&Shift != 0)
		return true
	}

	switch ev.Key {
	case Ctrl | 'g':
		e.anchor, e.pos = 0, len(e.text)
	case KeyBackspace, Shift | KeyBackspace:
		e.erase(e.left())
	case KeyDelete, Ctrl | 'd':
		e.erase(e.right())
	case Ctrl | 'w', Alt | KeyBackspace, Ctrl | KeyBackspace:
		e.erase(e.wordLeft())
	case Alt | 'd', Ctrl | KeyDelete, Alt | KeyDelete:
		e.erase(e.wordRight())
	case Ctrl | 'u':
		if to = e.lineStart(); to == e.pos {
			to = e.left() // join with the line before
		}
		e.erase(to)
	case Ctrl | 'k':
		if to = e.lineEnd(); to == e.pos {
			to = e.right()
		}
		e.erase(to)
	case Ctrl | 't':
		e.transpose()
	case Alt | 'u':
		e.mapWord(strings.ToUpper)
	case Alt | 'l':
		e.mapWord(strings.ToLower)
	case Alt | 'c':
		e.mapWord(func(w string) string {
			i := strings.IndexFunc(w, wordRune)
			if i < 0 {
				return w
			}
			r, n := utf8.DecodeRuneInString(w[i:])
			return w[:i] + string(unicode.ToTitle(r)) + strings.ToLower(w[i+n:])
		})
	default:
		r := ev.Key.Rune()
		if r == 0 {
			return false
		}
		e.insert(string(r))
	}
	return true
}

// snap returns the offset nearest to pos that is in s and not inside of a rune or a
// CR LF, as programs may set any.
func snap(s string, pos int) int {
	pos = min(max(pos, 0), len(s))
	if pos > 0 && s[pos-1] == '\r' && pos < len(s) && s[pos] == '\n' {
		return pos - 1
	}
	for i := pos - 1; i >= 0 && i > pos-utf8.UTFMax; i-- {
		if utf8.RuneStart(s[i]) {
			if _, n := utf8.DecodeRuneInString(s[i:]); i+n > pos {
				return i
			}
			break
		}
	}
	return pos
}

// move puts the cursor at an offset, extending the selection if asked to.
func (e *editor) move(to int, selecting bool) {
	if !selecting {
		e.anchor = -1
	} else if e.anchor < 0 {
		e.anchor = e.pos
	}
	e.pos = to
}

// erase deletes the selection, or if there is none, up to the given offset.
func (e *editor) erase(to int) {
	if e.anchor >= 0 && e.anchor != e.pos {
		to = e.anchor
	}
	e.anchor = -1
	e.replace(min(e.pos, to), max(e.pos, to), "")
}

func (e *editor) insert(s string) {
	if e.anchor >= 0 {
		e.erase(e.pos)
	}
	if e.limit > 0 {
		room := e.limit - utf8.RuneCountInString(e.text)
		for i := 0; i < len(s); {
			_, n, _ := next(s[i:]) // so as not to insert half a flag
			if strings.HasPrefix(s[i:], "\r\n") {
				n = 2
			}
			if room -= utf8.RuneCountInString(s[i : i+n]); room < 0 {
				s = s[:i]
				break
			}
			i += n
		}
	}
	e.replace(e.pos, e.pos, s)
}

// replace changes text[from:to] to s and puts the cursor after it.
func (e *editor) replace(from, to int, s string) {
	if from != to || s != "" {
		e.text = e.text[:from] + s + e.text[to:]
	}
	e.pos = from + len(s)
}

// transpose swaps the characters around the cursor, or the last two of a line.
func (e *editor) transpose() {
	e.anchor = -1
	at := e.pos
	if at > e.lineStart() && at == e.lineEnd() {
		e.pos = e.left()
	}
	a, b := e.left(), e.right()
	if a < e.lineStart() || a == e.pos || b == e.pos || e.text[b-1] == '\n' {
		e.pos = at
		return
	}
	e.replace(a, b, e.text[e.pos:b]+e.text[a:e.pos])
}

func (e *editor) mapWord(f func(string) string) {
	to := e.wordRight()
	e.anchor = -1
	e.replace(e.pos, to, f(e.text[e.pos:to]))
}

func (e *editor) right() int {
	if e.pos == len(e.text) {
		return e.pos
	}
	if strings.HasPrefix(e.text[e.pos:], "\r\n") {
		return e.pos + 2
	}
	_, n, _ := next(e.text[e.pos:])
	return e.pos + n
}

func (e *editor) left() int {
	i := e.lineStart()
	if i == e.pos {
		if strings.HasSuffix(e.text[:i], "\r\n") {
			return i - 2
		}
		return max(i-1, 0) // the line break, or the start of the text
	}
	// Characters can only be told apart going forward.
	for {
		_, n, _ := next(e.text[i:])
		if i+n >= e.pos {
			return i
		}
		i += n
	}
}

func (e *editor) lineStart() int { return strings.LastIndexByte(e.text[:e.pos], '\n') + 1 }

func (e *editor) lineEnd() int {
	if i := strings.IndexByte(e.text[e.pos:], '\n'); i >= 0 {
		if i > 0 && e.text[e.pos+i-1] == '\r' {
			i--
		}
		return e.pos + i
	}
	return len(e.text)
}

// wordRune includes combining characters and symbols.
func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r >= 0x300 }

func (e *editor) wordLeft() int {
	i, inWord := e.pos, false
	for i > 0 {
		r, n := utf8.DecodeLastRuneInString(e.text[:i])
		if inWord && !wordRune(r) {
			break
		}
		inWord = wordRune(r)
		i -= n
	}
	// Not in the middle of a character that begins with a digit or a sign.
	for j := strings.LastIndexByte(e.text[:i], '\n') + 1; j < i; {
		_, n, _ := next(e.text[j:])
		if j+n > i {
			return j
		}
		j += n
	}
	return i
}

func (e *editor) wordRight() int {
	i, inWord := e.pos, false
	for i < len(e.text) {
		r, n := utf8.DecodeRuneInString(e.text[i:])
		if inWord && !wordRune(r) {
			break
		}
		inWord = wordRune(r)
		i += n
	}
	return i
}

// Input is a single-line text field.
type Input struct {
	Text  string
	Pos   int    // the cursor, as a byte offset into Text
	Hint  string // shown while Text is empty
	Style Style
	Limit int  // maximum number of characters (runes), 0 means any
	Mask  rune // shown in place of every character if set, -1 shows nothing

	// Suggest lists possible completions. The first one that starts with Text,
	// in upper or lower case, is shown behind a cursor that is at the end. Tab
	// or Right accept it, Up and Down go through the alternatives.
	Suggest []string

	// Check, if set, validates the text after every change made by Handle and
	// Set. Its result is kept in Err.
	Check func(text string) error
	Err   error

	choice int    // among the suggestions that match
	typed  string // which are those for this
	dots   string // of Mask, for not making them in each frame
	off    int    // columns scrolled out on the left
	view   View
}

// Draw shows the field in the first row of v, with the terminal cursor in it if
// it has the focus.
func (in *Input) Draw(v View, focus bool) {
	v = v.Sub(0, 0, v.W, 1).Paint(in.Style)
	in.view = v
	in.Pos = snap(in.Text, in.Pos)
	text, before := in.masked(in.Text), in.masked(in.Text[:in.Pos])
	at := Width(before)
	in.off = max(min(in.off, at, Width(text)-v.W+1), at-v.W+1, 0)
	x := v.Print(-in.off, 0, Style{}, text)
	switch s := in.Suggestion(); {
	case in.Text == "":
		v.Print(0, 0, Style{Attr: Dim}, in.Hint)
	case focus && s != "":
		v.Print(x, 0, Style{Attr: Dim}, s[len(in.Text):])
	}
	if focus {
		v.Cursor(at-in.off, 0)
	}
}

func (in *Input) masked(s string) string {
	if in.Mask == 0 {
		return s
	}
	if in.Mask < 0 {
		return ""
	}
	n := 0
	for i := 0; i < len(s); n++ {
		_, k, _ := next(s[i:])
		i += k
	}
	if n == 0 {
		return ""
	}
	dot, size := utf8.DecodeRuneInString(in.dots)
	if size == 0 || len(in.dots) < n*size || dot != in.Mask {
		in.dots = strings.Repeat(string(in.Mask), n)
		_, size = utf8.DecodeRuneInString(in.dots)
	}
	return in.dots[:n*size]
}

var oneLine = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// Suggestion returns the completion on offer, or "" if there is none.
func (in *Input) Suggestion() string { return in.suggestion(0) }

// suggestion returns the one d places after the current one and makes it so.
func (in *Input) suggestion(d int) string {
	if in.Text == "" || in.Mask != 0 || in.Pos != len(in.Text) {
		return ""
	}
	n := 0
	for _, s := range in.Suggest {
		if in.completes(s) {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	if in.typed != in.Text {
		in.typed, in.choice = in.Text, 0
	}
	in.choice = ((in.choice+d)%n + n) % n
	i := in.choice
	for _, s := range in.Suggest {
		if in.completes(s) {
			if i--; i < 0 {
				return s
			}
		}
	}
	return ""
}

func (in *Input) completes(s string) bool {
	return len(s) > len(in.Text) && strings.EqualFold(s[:len(in.Text)], in.Text) &&
		(in.Limit <= 0 || utf8.RuneCountInString(s) <= in.Limit)
}

// Set changes the text and puts the cursor at the end of it. Like a paste, text is
// cut off at the limit, and its line breaks become spaces.
func (in *Input) Set(text string) {
	e := editor{anchor: -1, limit: in.Limit}
	e.insert(oneLine.Replace(text))
	in.Text = e.text + "." // in any case a change, so that it is checked
	in.change(e.text, e.pos)
}

// Handle processes typing, pasting, clicks and the usual editing keys. It leaves
// Enter and Esc to the caller, and unless there is a suggestion also Tab, Up and
// Down.
func (in *Input) Handle(ev Event) bool {
	in.Pos = snap(in.Text, in.Pos)
	if ev.Kind == EventMouse {
		x, _, ok := in.view.Hit(ev)
		if !ok || ev.Key != MouseLeft {
			return false
		}
		if in.Mask < 0 {
			in.Pos = len(in.Text)
			return true
		}
		in.Pos = 0
		if in.Mask == 0 {
			in.Pos = offset(in.Text, in.off+x)
			return true
		}
		for n := (in.off + x) / max(Width(in.masked("x")), 1); n > 0 && in.Pos < len(in.Text); n-- {
			_, k, _ := next(in.Text[in.Pos:])
			in.Pos += k
		}
		return true
	}
	if s := in.Suggestion(); s != "" {
		switch ev.Key {
		case KeyTab, KeyRight:
			in.change(s, len(s))
			return true
		case KeyUp:
			in.suggestion(-1)
			return true
		case KeyDown:
			in.suggestion(1)
			return true
		}
	}
	if in.Mask != 0 { // do not give away where words begin
		switch ev.Key &^ Shift {
		case Ctrl | KeyLeft, Alt | KeyLeft, Alt | 'b':
			ev.Key = KeyHome
		case Ctrl | KeyRight, Alt | KeyRight, Alt | 'f':
			ev.Key = KeyEnd
		case Ctrl | 'w', Alt | KeyBackspace, Ctrl | KeyBackspace:
			ev.Key = Ctrl | 'u'
		case Alt | 'd', Ctrl | KeyDelete, Alt | KeyDelete:
			ev.Key = Ctrl | 'k'
		case Alt | 'u', Alt | 'l', Alt | 'c':
			return true
		}
	}
	ev.Text = oneLine.Replace(ev.Text)
	e := editor{in.Text, in.Pos, -1, in.Limit}
	used := e.handle(ev)
	in.change(e.text, e.pos)
	return used
}

func (in *Input) change(text string, pos int) {
	changed := text != in.Text
	in.Text, in.Pos = text, pos
	if changed {
		in.choice = 0
		if in.Check != nil {
			in.Err = in.Check(text)
		}
	}
}

// TextArea is a multi-line text editor. Long lines are wrapped. Changing Text or
// Pos removes the selection.
type TextArea struct {
	Text    string
	Pos     int    // the cursor, as a byte offset into Text
	Hint    string // shown while Text is empty
	Style   Style
	Limit   int  // maximum number of characters (runes), 0 means any
	Numbers bool // show line numbers

	anchor int // the other end of the selection plus 1, 0 if there is none
	drag   bool
	text   string // Text and Pos as of when anchor and column were set
	pos    int
	column int // where Up and Down try to stay plus 1, 0 if not moving
	top    int
	lines  lines
	view   View
}

// Draw shows the text, scrolled so that the cursor is visible, and puts the
// terminal cursor there if it has the focus.
func (t *TextArea) Draw(v View, focus bool) {
	v = v.Paint(t.Style)
	gutter := View{}
	if t.Numbers {
		t.lines.n = strings.Count(t.Text, "\n") + 1
		gutter = t.lines.numbers(&v)
	}
	t.view = v
	t.layout()
	if t.Text == "" {
		v.Text(Style{Attr: Dim}, t.Hint, 0)
	}
	from, to := t.Selection()
	cur := t.lines.find(t.Pos)
	t.top = max(min(t.top, cur, len(t.lines.at)-v.H), cur-v.H+1, 0)
	for y := 0; y < v.H && t.top+y < len(t.lines.at); y++ {
		l := t.lines.at[t.top+y]
		row := v.Sub(0, y, v.W, 1)
		row.Print(0, 0, Style{}, t.Text[l.start:l.end])
		row.overprint(0, t.Text, l, 1, func(int) (int, int, Style) { return from, to, Style{Attr: Reverse} })
		if gutter.W > 0 {
			l.drawNumber(gutter, y)
		}
	}
	if focus {
		v.Cursor(min(t.col(cur), v.W-1), cur-t.top)
	}
}

// layout brings the wrapped lines up to date with the text.
func (t *TextArea) layout() {
	t.clamp()
	if t.view.W > 0 {
		t.lines.layout(t.Text, max(t.view.W-1, 1)) // the cursor may be at the end
	} else {
		t.lines.layout(t.Text, 0)
	}
}

// clamp accounts for the program having changed Text or Pos.
func (t *TextArea) clamp() {
	if (t.anchor > 0 || t.column > 0) && (t.Text != t.text || t.Pos != t.pos) {
		t.anchor, t.column = 0, 0
	}
	t.Pos = snap(t.Text, t.Pos)
}

// Lines returns the number of rows it takes to show all of the text in a view that
// is w columns wide, for making room for it.
func (t *TextArea) Lines(w int) int {
	if t.Numbers {
		v := View{W: w}
		t.lines.n = strings.Count(t.Text, "\n") + 1
		t.lines.numbers(&v)
		w = v.W
	}
	t.lines.layout(t.Text, max(w-1, 1))
	return len(t.lines.at)
}

// col returns the cursor's column on its line.
func (t *TextArea) col(line int) int { return Width(t.Text[t.lines.at[line].start:t.Pos]) }

// Selection returns the selected range of Text, which may be empty.
func (t *TextArea) Selection() (from, to int) {
	t.clamp()
	if t.anchor == 0 {
		return t.Pos, t.Pos
	}
	return min(t.anchor-1, t.Pos), max(t.anchor-1, t.Pos)
}

// Select selects a range of Text and puts the cursor at the end of it.
func (t *TextArea) Select(from, to int) {
	t.Pos, t.anchor = snap(t.Text, to), snap(t.Text, from)+1
	t.text, t.pos, t.column = t.Text, t.Pos, 0
}

// Selected returns the selected text. To copy it, pass it to [Term.Copy].
func (t *TextArea) Selected() string {
	from, to := t.Selection()
	return t.Text[from:to]
}

// Cursor returns the line and column of the cursor counting from 0, where the
// column is measured in terminal columns.
func (t *TextArea) Cursor() (line, col int) {
	t.clamp()
	start := strings.LastIndexByte(t.Text[:t.Pos], '\n') + 1
	return strings.Count(t.Text[:start], "\n"), Width(t.Text[start:t.Pos])
}

// Handle processes typing, pasting, the usual editing keys, and selecting text
// with Shift or the mouse. It leaves Esc and Tab to the caller. To insert a tab,
// pass it Event{Kind: EventPaste, Text: "\t"}.
func (t *TextArea) Handle(ev Event) bool {
	t.layout()
	e := editor{t.Text, t.Pos, t.anchor - 1, t.Limit}
	shift := ev.Key&Shift != 0
	vertical, used := 0, true
	switch ev.Key &^ Shift {
	case KeyEnter:
		e.insert("\n")
	case KeyUp, Ctrl | 'p':
		vertical = -1
	case KeyDown, Ctrl | 'n':
		vertical = 1
	case KeyPgUp:
		vertical = -max(t.view.H-1, 1)
	case KeyPgDn:
		vertical = max(t.view.H-1, 1)
	default:
		if ev.Kind != EventMouse {
			used = e.handle(ev)
			break
		}
		x, y, ok := t.view.Hit(ev)
		if ev.Key&^mods == MouseRelease {
			ev.Key = MouseRelease // whatever is held by now
		}
		switch ev.Key &^ Shift {
		case WheelUp:
			vertical = -3
		case WheelDown:
			vertical = 3
		case MouseLeft:
			if t.drag = ok; ok {
				e.move(t.at(x, y), shift)
			}
		case MouseRelease:
			ok, t.drag = t.drag, false
		case MouseDrag: // also when it leaves the view
			if ok = t.drag; ok {
				e.move(t.at(x, min(max(y, -1), t.view.H)), true)
			}
		default:
			ok = false
		}
		if !ok {
			return false
		}
	}
	if vertical != 0 {
		line := t.lines.find(t.Pos)
		if t.column == 0 {
			t.column = t.col(line) + 1
		}
		to := line + vertical
		switch {
		case line == 0 && to < 0:
			e.move(0, shift)
		case line == len(t.lines.at)-1 && to > line:
			e.move(len(t.Text), shift)
		default:
			e.move(t.offset(to, t.column-1), shift)
		}
	} else if used {
		t.column = 0
	}
	t.Text, t.Pos, t.anchor = e.text, e.pos, e.anchor+1
	t.text, t.pos = t.Text, t.Pos
	return used
}

// at returns the offset of what is shown at x, y.
func (t *TextArea) at(x, y int) int { return t.offset(t.top+y, x) }

func (t *TextArea) offset(line, col int) int {
	line = min(max(line, 0), len(t.lines.at)-1)
	l := t.lines.at[line]
	i := offset(t.Text[l.start:l.end], max(col, 0))
	if i > 0 && l.start+i == l.end && line+1 < len(t.lines.at) && t.lines.at[line+1].start == l.end {
		// The end of this line is the start of the next one, since it was
		// wrapped in the middle of a word. Stay on this one.
		e := editor{text: t.Text[l.start:l.end], pos: i}
		i = e.left()
	}
	return l.start + i
}

// Viewport shows a text that is larger than the screen. Text is plain; for colours
// use Style and Spans, not escape sequences.
type Viewport struct {
	Top     int   // first line shown, after wrapping
	Left    int   // columns scrolled to the right, unless Wrap is set
	Wrap    bool  // break long lines
	Numbers bool  // show line numbers
	Follow  bool  // stay at the end when the text grows, if it is there already
	Mark    Style // of highlighted text, zero means Reverse

	// Style, if set, returns the style of a line of the text, counting from 0.
	// If the text ends in a line break there is an empty line after that.
	Style func(line int) Style

	// Spans, if set, returns the parts of a line that have a style of their
	// own, in order. It is only called for visible lines.
	Spans func(line int) []Span

	marks [][]int
	mark  int
	seek  bool // the current mark is to be made visible
	lines lines
	view  View
}

// Span is a range of bytes of a line of text and how to draw it.
type Span struct {
	From, To int
	Style    Style
}

// Draw shows text. Only what comes after the first difference from the last text
// takes time to process, so it is fine to add to a large one all the time, but not
// to also cut it off at the beginning.
func (p *Viewport) Draw(v View, text string) { p.draw(v, text, p.Spans, p.follow()) }

func (p *Viewport) follow() bool { return p.Follow && !p.seek && (p.lines.at == nil || p.AtEnd()) }

func (p *Viewport) draw(v View, text string, all func(line int) []Span, follow bool) {
	gutter := View{}
	if p.Numbers {
		if p.lines.n == 0 || p.lines.text != text {
			p.lines.n = strings.Count(text, "\n") + 1
		}
		gutter = p.lines.numbers(&v)
	}
	p.view = v
	width := 0
	if p.Wrap {
		width = max(v.W, 1)
	}
	if p.lines.width != width && len(p.lines.at) > 0 && !follow {
		// Keep showing the same part of the text.
		at := p.lines.at[min(max(p.Top, 0), len(p.lines.at)-1)].start
		p.lines.layout(text, width)
		p.Top = p.lines.find(at)
	}
	p.lines.layout(text, width)
	if p.seek && p.mark < len(p.marks) {
		m := p.marks[p.mark]
		at := min(max(m[0], 0), len(text))
		l := p.lines.find(at)
		p.Top = max(min(p.Top, l), l-v.H+1)
		if !p.Wrap {
			x := Width(text[p.lines.at[l].start:at])
			w := Width(text[at:min(max(m[1], at), max(p.lines.at[l].end, at))])
			p.Left = min(max(p.Left, x+w-v.W), x)
		}
	}
	p.seek = false
	if follow {
		p.Top = len(p.lines.at)
	}
	p.scroll(0, 0)

	begin := 0 // of the line of text that a row belongs to
	var spans []Span
	if all != nil {
		k := p.Top
		for k > 0 && !p.lines.at[k].first {
			k--
		}
		begin = p.lines.at[k].start
		if p.Top < len(p.lines.at) && v.H > 0 {
			spans = all(p.lines.at[k].num)
		}
	}
	first := 0 // mark that may be visible
	if len(p.marks) > 0 && v.H > 0 {
		hi := len(p.marks)
		for first < hi {
			if m := (first + hi) / 2; p.marks[m][1] <= p.lines.at[p.Top].start {
				first = m + 1
			} else {
				hi = m
			}
		}
	}
	for y := 0; y < v.H && p.Top+y < len(p.lines.at); y++ {
		l := p.lines.at[p.Top+y]
		row := v.Sub(0, y, v.W, 1)
		if p.Style != nil {
			row = row.Paint(p.Style(l.num))
		}
		row.Print(-p.Left, 0, Style{}, text[l.start:l.end])
		if l.first {
			begin = l.start
			if all != nil && y > 0 {
				spans = all(l.num)
			}
		}
		if all != nil {
			for len(spans) > 0 && spans[0].To <= l.start-begin {
				spans = spans[1:]
			}
			row.overprint(-p.Left, text, l, len(spans), func(i int) (int, int, Style) {
				return begin + min(max(spans[i].From, 0), len(text)), begin + min(spans[i].To, len(text)), spans[i].Style
			})
		}
		row.overprint(-p.Left, text, l, len(p.marks)-first, func(i int) (int, int, Style) {
			st := p.Mark
			if st == (Style{}) {
				st.Attr = Reverse
			}
			if first+i == p.mark {
				st.Attr |= Bold | Underline
			}
			return p.marks[first+i][0], p.marks[first+i][1], st
		})
		if gutter.W > 0 {
			l.drawNumber(gutter, y)
		}
	}
}

func (p *Viewport) scroll(dx, dy int) {
	end := p.hidden()
	p.Top = max(min(p.Top, end), 0)
	p.Top = max(min(p.Top+dy, end), 0)
	p.Left = max(min(p.Left, p.lines.widest-p.view.W), 0)
	p.Left = max(min(p.Left+dx, p.lines.widest-p.view.W), 0)
}

// AtEnd reports whether the last line is visible.
func (p *Viewport) AtEnd() bool { return p.Top >= p.hidden() }

// hidden returns the number of lines that there is no room for.
func (p *Viewport) hidden() int { return max(len(p.lines.at)-max(p.view.H, 1), 0) }

// Percent returns how far down the text is scrolled, from 0 to 100.
func (p *Viewport) Percent() int {
	if hidden := p.hidden(); hidden > 0 {
		return min(max(p.Top, 0), hidden) * 100 / hidden
	}
	return 100
}

// Lines returns the number of lines after wrapping, for View.Scrollbar.
func (p *Viewport) Lines() int { return len(p.lines.at) }

// Highlighted returns the number of the current highlight, counting from 0, and
// how many there are.
func (p *Viewport) Highlighted() (current, total int) { return p.mark, len(p.marks) }

// Highlight marks parts of the text and makes the first of them visible. The
// format is that of regexp's FindAllStringIndex. Use UpdateHighlight after the text
// has changed.
func (p *Viewport) Highlight(marks [][]int) {
	p.marks, p.mark, p.seek = marks, 0, len(marks) > 0
}

// UpdateHighlight is like Highlight, but neither scrolls nor goes back to the
// first of them.
func (p *Viewport) UpdateHighlight(marks [][]int) {
	p.marks, p.mark = marks, max(min(p.mark, len(marks)-1), 0)
	p.seek = p.seek && len(marks) > 0
}

// Next goes to the d-th highlight after the current one, or before it if d is
// negative.
func (p *Viewport) Next(d int) {
	if n := len(p.marks); n > 0 {
		p.mark = ((p.mark+d%n)%n + n) % n
		p.seek = true
	}
}

// Handle processes the arrow, paging, Home and End keys, Space, Ctrl+U and Ctrl+D
// for half a page, and the mouse wheel.
func (p *Viewport) Handle(ev Event) bool {
	if _, _, ok := p.view.Hit(ev); ev.Kind == EventMouse && !ok {
		return false
	}
	page := max(p.view.H-1, 1)
	switch ev.Key {
	case KeyUp:
		p.scroll(0, -1)
	case KeyDown:
		p.scroll(0, 1)
	case WheelUp:
		p.scroll(0, -3)
	case WheelDown:
		p.scroll(0, 3)
	case KeyPgUp:
		p.scroll(0, -page)
	case KeyPgDn, ' ':
		p.scroll(0, page)
	case Ctrl | 'u':
		p.scroll(0, -max(page/2, 1))
	case Ctrl | 'd':
		p.scroll(0, max(page/2, 1))
	case KeyLeft, WheelLeft, Shift | WheelUp:
		p.scroll(-6, 0)
	case KeyRight, WheelRight, Shift | WheelDown:
		p.scroll(6, 0)
	case KeyHome:
		p.scroll(0, -len(p.lines.at))
	case KeyEnd:
		p.scroll(0, len(p.lines.at))
	default:
		return false
	}
	return true
}
