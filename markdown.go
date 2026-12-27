package ktui

import (
	"bytes"
	"html"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Markdown shows a text that is written in Markdown. It scrolls, follows a text that
// grows and marks parts of it like the Viewport it is made of, whose Wrap, Numbers,
// Style and Spans it sets itself. Lines of code and tables that are too wide for the
// view can be scrolled to the right.
//
// It knows headings, lists, quotes, code, rules, tables, links, emphasis and
// strikethrough. Blank lines separate blocks only where the source has some. What it
// does not know, such as HTML and references to links, is text like any other.
// The address of a link is shown after its text, unless they are the same or it leads
// to a heading. Left out are the titles of links, the languages of blocks of code, and
// the addresses of images that have a description.
type Markdown struct {
	Viewport

	// Zero values mean bold for headings, underlined for links, yellow for code,
	// and dim for Line: rules, the bar beside a quote, the lines of a table, and
	// the addresses of links.
	Heading, Link, Code, Line Style

	last  markdownKey
	text  string
	rows  []markdownRow
	spans []Span // of all rows, relative to the beginning of theirs
	top   int    // scrolled to here when the width changed,
	at    int    // in order to show this part
}

// markdownKey is all that the result depends on.
type markdownKey struct {
	source                    string
	width                     int
	heading, link, code, line Style
}

type markdownRow struct {
	spans int // where those of the next row begin
	at    int // how much comes before it, no matter how wide the rows are
}

// Draw shows source. If that or the width has changed since the last time, it takes
// time in proportion to the length of the text.
func (m *Markdown) Draw(v View, source string) {
	follow := m.follow()
	m.Wrap, m.Numbers, m.Style, m.Spans = false, false, nil, nil
	key := markdownKey{source, v.W, m.Heading, m.Link, m.Code, m.Line}
	if key != m.last {
		resized := key.width != m.last.width && len(m.rows) > 0
		if m.top != m.Top && resized {
			m.at = m.rows[min(max(m.Top, 0), len(m.rows)-1)].at
		}
		m.top = -1
		m.last = key
		p := markdown{Markdown: m, out: make([]byte, 0, len(source)+len(source)/4), gap: -1}
		m.rows, m.spans = m.rows[:0], m.spans[:0]
		p.parse(source)
		m.text = string(p.out)
		if resized {
			// Keep showing the same part of the text.
			i := sort.Search(len(m.rows), func(i int) bool { return m.rows[i].at >= m.at })
			if i > 0 && (i == len(m.rows) || m.rows[i].at > m.at) {
				i--
			}
			m.Top, m.top = i, i
		}
	}
	m.draw(v, m.text, m.line, follow)
}

// Shown returns the text as it is displayed, which is what Highlight refers to. It
// changes with the width of the view.
func (m *Markdown) Shown() string { return m.text }

func (m *Markdown) line(i int) []Span {
	if i >= len(m.rows) {
		return nil
	}
	from := 0
	if i > 0 {
		from = m.rows[i-1].spans
	}
	return m.spans[from:m.rows[i].spans]
}

const (
	markdownDepth = 16 // of lists and quotes. What is deeper is text
	markdownCols  = 32 // of a table. What has more is text
	markdownWidth = 10 // of text, even if there is no room for it
	markdownCell  = 8  // width that cells of a table are not wrapped below
)

// markdown turns a source into rows. Its text may be hostile: nothing here may take
// more than linear time, or produce more than some hundred bytes for one.
type markdown struct {
	*Markdown
	out   []byte
	start int // of the row in out
	at    int
	boxes []markdownBox // that the current line is in
	gap   int           // a blank line belongs before the next row, inside of this many boxes

	para   []byte     // lines of a paragraph
	table  [][]string // or cells of a table
	align  []byte
	fence  string // or else what a block of code ends with
	indent int    // of the fence

	above  markdownBox // that ended just before, if it was an item
	pieces []markdownPiece
	open   []markdownOpen // brackets
	runs   []markdownRun  // of * _ and ~
	begun  [3][]int       // which of them may still begin something
}

// markdownBox is a quote or an item of a list.
type markdownBox struct {
	quote  bool
	fresh  bool   // nothing has been shown in it
	indent int    // of what is in an item
	label  string // of an item
	number int
}

func (p *markdown) parse(s string) {
	for s != "" {
		line := s
		if i := strings.IndexByte(s, '\n'); i < 0 {
			s = ""
		} else {
			line, s = s[:i], s[i+1:]
		}
		p.source(untab(strings.TrimSuffix(line, "\r")))
	}
	p.close()
	p.leave(0)
	if len(p.out) > 0 {
		p.out = p.out[:len(p.out)-1] // the last line break
	}
}

// untab replaces tabs by spaces up to the next multiple of 4 columns.
func untab(s string) string {
	if strings.IndexByte(s, '\t') < 0 {
		return s
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			b.WriteString("    "[col%4:])
			col = 0
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}

// blanks returns how many spaces s begins with.
func blanks(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

// source processes a line of the source.
func (p *markdown) source(s string) {
	n := 0 // boxes that go on
	for ; n < len(p.boxes); n++ {
		b, k := &p.boxes[n], blanks(s)
		if b.quote {
			if k > 3 || k == len(s) || s[k] != '>' {
				break
			}
			s = strings.TrimPrefix(s[k+1:], " ")
		} else if k >= b.indent || k == len(s) {
			s = s[min(b.indent, len(s)):]
		} else {
			break
		}
	}
	k := blanks(s)
	if p.fence != "" && n == len(p.boxes) {
		if rest := strings.TrimRight(s[k:], " "); k < 4 && len(rest) >= len(p.fence) && strings.Trim(rest, p.fence[:1]) == "" {
			p.fence = ""
		} else {
			p.code(s[min(k, p.indent):])
		}
		return
	}
	if k == len(s) {
		same := n == len(p.boxes)
		p.leave(n)
		p.close()
		if same && n > 0 && p.boxes[n-1].fresh && !p.boxes[n-1].quote {
			n-- // an item cannot begin with a blank line
			p.leave(n)
		}
		if p.gap = n; n > 0 && p.boxes[n-1].fresh {
			p.gap = -1
		}
		return
	}
	if n < len(p.boxes) {
		if len(p.para) > 0 && !p.begins(s) {
			if !p.header(s, n) {
				p.add(s)
			}
			return
		}
		p.leave(n)
	}
	for k = blanks(s); k < 4 && len(p.boxes) < markdownDepth; k = blanks(s) {
		b := markdownBox{fresh: true}
		if s[k] == '>' {
			b.quote = true
			s = strings.TrimPrefix(s[k+1:], " ")
		} else if n := marker(s[k:]); n > 0 && !(rule(s[k:]) || (len(p.para) > 0 || p.table != nil) && (strings.TrimSpace(s[k+n:]) == "" || s[k] >= '0' && s[k] <= '9' && s[k:k+n] != "1." && s[k:k+n] != "1)")) {
			if b.label = "• "; n > 1 {
				b.number, _ = strconv.Atoi(s[k : k+n-1])
				if a := p.above.label; a != "" && a[len(a)-2] == s[k+n-1] {
					b.number = p.above.number + 1
				}
				b.label = strconv.Itoa(b.number) + s[k+n-1:k+n] + " "
			}
			s = s[k+n:]
			b.indent = k + n + 1
			if in := blanks(s); in < len(s) && in < 5 {
				b.indent += in - 1
			}
			s = s[min(b.indent-k-n, len(s)):]
		} else {
			break
		}
		p.close()
		p.above = markdownBox{}
		p.boxes = append(p.boxes, b)
		if blanks(s) == len(s) {
			return
		}
	}
	p.leaf(s, k)
}

// leaf processes what is left of a line after the k spaces that s begins with.
func (p *markdown) leaf(s string, k int) {
	p.above = markdownBox{}
	if k > 3 {
		if p.table != nil {
			p.table = append(p.table, cells(s, len(p.align)))
		} else if len(p.para) > 0 {
			p.add(s)
		} else {
			p.close()
			p.code(s[4:])
		}
		return
	}
	all := s
	s = strings.TrimRight(s[k:], " ")
	c := s[0]
	if n := hashes(s); n > 0 {
		p.close()
		s = strings.TrimLeft(s[n:], " ")
		if t := strings.TrimRight(s, "#"); t == "" || t[len(t)-1] == ' ' {
			s = strings.TrimRight(t, " ")
		}
		p.heading(s, n)
		return
	}
	if len(p.para) > 0 && (c == '=' || c == '-') && strings.Trim(s, s[:1]) == "" {
		s = string(p.para)
		p.para = p.para[:0]
		if c == '=' {
			p.heading(s, 1)
		} else {
			p.heading(s, 2)
		}
		return
	}
	if n := fence(s); n > 0 {
		p.close()
		p.fence, p.indent = s[:n], k
		return
	}
	if rule(s) {
		p.close()
		p.begin()
		p.line(strings.Repeat("─", min(p.room(), 80)))
		p.end(1)
		return
	}
	if p.table != nil {
		p.table = append(p.table, cells(s, len(p.align)))
		return
	}
	if len(p.para) > 0 && p.header(s, len(p.boxes)) {
		return
	}
	p.add(all)
}

// marker returns the length of the - or 1. that an item of a list begins with.
func marker(s string) int {
	n := 0
	if c := s[0]; c != '-' && c != '*' && c != '+' {
		for n < len(s) && n < 9 && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		if n == 0 || n == len(s) || s[n] != '.' && s[n] != ')' {
			return 0
		}
	}
	if n++; n < len(s) && s[n] != ' ' {
		return 0
	}
	return n
}

// rule reports whether s is a line like *** or - - -.
func rule(s string) bool {
	return strings.IndexByte("-*_", s[0]) >= 0 && strings.Trim(s, s[:1]+" ") == "" && strings.Count(s, s[:1]) > 2
}

// hashes returns the level of the heading that s is, such as 2 for ## a, or 0.
func hashes(s string) int {
	if n := len(s) - len(strings.TrimLeft(s, "#")); n < 7 && (n == len(s) || s[n] == ' ') {
		return n
	}
	return 0
}

// fence returns the length of the ``` or ~~~ that a block of code begins with.
func fence(s string) int {
	if s[0] != '`' && s[0] != '~' {
		return 0
	}
	if n := len(s) - len(strings.TrimLeft(s, s[:1])); n > 2 && (s[0] == '~' || strings.IndexByte(s[n:], '`') < 0) {
		return n
	}
	return 0
}

// begins reports whether s begins something that ends a paragraph in a box around it.
func (p *markdown) begins(s string) bool {
	k := blanks(s)
	if k > 3 {
		return false
	}
	s = s[k:]
	return s[0] == '>' || marker(s) > 0 || rule(s) || hashes(s) > 0 || fence(s) > 0
}

// add adds a line to the paragraph.
func (p *markdown) add(s string) {
	if p.table != nil {
		p.close()
	}
	if len(p.para) > 0 {
		p.para = append(p.para, '\n')
	}
	p.para = append(p.para, strings.TrimLeft(s, " ")...)
}

// close ends a paragraph, table or block of code.
func (p *markdown) close() {
	p.fence = ""
	if len(p.para) > 0 {
		s := strings.TrimRight(string(p.para), " ")
		p.para = p.para[:0]
		p.flow(p.inline(s, Style{}))
	}
	if t := p.table; t != nil {
		p.table = nil
		p.grid(t)
	}
}

// leave ends all boxes but the first n.
func (p *markdown) leave(n int) {
	if n == len(p.boxes) {
		return
	}
	p.close()
	if slices.ContainsFunc(p.boxes[n:], func(b markdownBox) bool { return b.fresh && !b.quote }) {
		p.begin() // an empty item
		p.end(1)
	}
	p.boxes, p.gap, p.above = p.boxes[:n], min(p.gap, n), p.boxes[n]
}

// room returns the width of what is in the boxes.
func (p *markdown) room() int {
	w := p.last.width
	for _, b := range p.boxes {
		if w -= 2; !b.quote {
			w -= Width(b.label) - 2
		}
	}
	return max(w, markdownWidth)
}

func (p *markdown) lineStyle() Style { return either(p.Line, Style{Attr: Dim}) }

// begin begins a row.
func (p *markdown) begin() {
	if p.gap >= 0 && len(p.rows) > 0 {
		p.sides(p.boxes[:p.gap])
		p.end(1)
	}
	p.gap, p.above = -1, markdownBox{}
	p.sides(p.boxes)
}

// end ends a row that has n bytes of the text.
func (p *markdown) end(n int) {
	p.out = append(p.out, '\n')
	p.at += n
	p.rows[len(p.rows)-1].spans = len(p.spans)
}

// sides draws what is to the left of a row in boxes.
func (p *markdown) sides(boxes []markdownBox) {
	p.rows = append(p.rows, markdownRow{at: p.at})
	p.start = len(p.out)
	bars := 0
	for i := range boxes {
		b := &boxes[i]
		if b.quote {
			bars++
			continue
		}
		p.line(strings.Repeat("│ ", bars))
		bars = 0
		if b.fresh {
			p.out = append(p.out, b.label...)
		} else {
			p.out = append(p.out, strings.Repeat(" ", Width(b.label))...)
		}
	}
	p.line(strings.Repeat("│ ", bars))
	for i := range boxes {
		boxes[i].fresh = false
	}
}

// line adds s in the style of lines.
func (p *markdown) line(s string) {
	p.part(s, []Span{{0, len(s), p.lineStyle()}}, 0, len(s))
}

// part adds a part of s to the row, and returns the spans of what comes after it.
func (p *markdown) part(s string, spans []Span, from, to int) []Span {
	d := len(p.out) - p.start - from
	for i, sp := range spans {
		if sp.From >= to {
			spans = spans[i:]
			break
		}
		if a, b := max(sp.From, from), min(sp.To, to); a < b {
			p.span(Span{a + d, b + d, sp.Style})
		}
		if sp.To > to || i == len(spans)-1 {
			spans = spans[i:]
			break
		}
	}
	p.out = append(p.out, s[from:to]...)
	return spans
}

// span adds sp to the row, and to the last one if that goes on.
func (p *markdown) span(sp Span) {
	first := 0
	if len(p.rows) > 1 {
		first = p.rows[len(p.rows)-2].spans
	}
	if n := len(p.spans); n > first && p.spans[n-1].To == sp.From && p.spans[n-1].Style == sp.Style {
		p.spans[n-1].To = sp.To
	} else {
		p.spans = append(p.spans, sp)
	}
}

// solid returns how much of s is there whatever the width.
func solid(s string) int { return len(s) - strings.Count(s, " ") }

// flow adds text, wrapped to the room that there is.
func (p *markdown) flow(s string, spans []Span) {
	w := p.room()
	for i := 0; ; {
		end, resume := wrap(s[i:], w)
		p.begin()
		spans = p.part(s, spans, i, i+end)
		n := solid(s[i : i+resume])
		if i += resume; i < len(s) {
			i += blanks(s[i:]) // rather than have rows of them
		}
		if i == len(s) {
			p.end(n + 1)
			return
		}
		p.end(n)
	}
}

func (p *markdown) heading(s string, level int) {
	st := either(p.Heading, Style{Attr: Bold})
	if level == 1 {
		st.Attr |= Underline
	}
	p.flow(p.inline(s, st))
}

func (p *markdown) code(s string) {
	p.begin()
	p.part("  "+s, []Span{{2, 2 + len(s), p.codeStyle()}}, 0, 2+len(s))
	p.end(1 + len(s))
}

func (p *markdown) codeStyle() Style { return either(p.Code, Style{Fg: Yellow}) }

func either(st, otherwise Style) Style {
	if st == (Style{}) {
		return otherwise
	}
	return st
}

// header begins a table if s is the line below its header. The table is in the first n
// boxes.
func (p *markdown) header(s string, n int) bool {
	if strings.Trim(s, "|-: ") != "" || !strings.Contains(s, "|") {
		return false
	}
	begin := bytes.LastIndexByte(p.para, '\n') + 1
	head, below := cells(string(p.para[begin:]), markdownCols+1), cells(s, markdownCols+1)
	if len(head) != len(below) || len(head) > markdownCols || n < len(p.boxes) && begin == 0 {
		return false
	}
	align := make([]byte, len(below))
	for i, c := range below {
		if t := strings.TrimSuffix(strings.TrimPrefix(c, ":"), ":"); t == "" || strings.Trim(t, "-") != "" {
			return false
		}
		if c[len(c)-1] == ':' {
			if align[i] = 'r'; c[0] == ':' {
				align[i] = 'c'
			}
		}
	}
	p.para = p.para[:max(begin-1, 0)]
	p.leave(n)
	p.close()
	p.table, p.align = [][]string{head}, align
	return true
}

// cells splits a row of a table into up to n cells.
func cells(s string, n int) (all []string) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "|")
	add := func(c string) {
		all = append(all, strings.ReplaceAll(strings.TrimSpace(c), "\\|", "|"))
	}
	begin := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
		} else if s[i] == '|' && (i == len(s)-1 || len(all) < n-1) {
			add(s[begin:i])
			begin = i + 1
		}
	}
	if begin < len(s) || len(all) == 0 {
		add(s[begin:])
	}
	return all
}

// grid adds a table. Columns become narrower if there is not enough room.
func (p *markdown) grid(table [][]string) {
	type cell struct {
		s     string
		spans []Span
		at    int // what comes before has been added
	}
	rows := make([][]cell, len(table))
	widths := make([]int, len(p.align))
	for y, row := range table {
		st := Style{}
		if y == 0 {
			st.Attr = Bold
		}
		rows[y] = make([]cell, len(row))
		for x, s := range row {
			c := &rows[y][x]
			c.s, c.spans = p.inline(s, st)
			widths[x] = max(widths[x], Width(c.s), 1)
		}
	}
	room := p.room() - 3*(len(widths)-1)
	most := sort.Search(p.room(), func(most int) bool {
		sum := 0
		for _, w := range widths {
			sum += min(w, most+1)
		}
		return sum > room
	})
	for x := range widths {
		widths[x] = min(widths[x], max(most, markdownCell))
	}
	for y, row := range rows {
		for more := true; more; {
			more = false
			p.begin()
			n, blanks := 0, 0
			for x := range row {
				if x > 0 {
					p.out = append(p.out, strings.Repeat(" ", blanks)...)
					p.line(" │ ")
				}
				c := &row[x]
				end, resume := wrap(c.s[c.at:], widths[x])
				text := c.s[c.at : c.at+end]
				blanks = max(widths[x]-Width(text), 0)
				left := 0
				switch p.align[x] {
				case 'r':
					left = blanks
				case 'c':
					left = blanks / 2
				}
				if text == "" {
					left = 0
				}
				p.out = append(p.out, strings.Repeat(" ", left)...)
				blanks -= left
				c.spans = p.part(c.s, c.spans, c.at, c.at+end)
				n += solid(c.s[c.at : c.at+resume])
				c.at += resume
				c.at = len(c.s) - len(strings.TrimLeft(c.s[c.at:], " "))
				more = more || c.at < len(c.s)
			}
			p.end(n)
		}
		p.at++
		if y == 0 {
			p.begin()
			for x, w := range widths {
				if x > 0 {
					p.line("─┼─")
				}
				p.line(strings.Repeat("─", w))
			}
			p.end(1)
		}
	}
}

// markdownPiece is a piece of the text of a paragraph.
type markdownPiece struct {
	text    string
	off, on [4]int32 // how many of a kind end before the text, or begin after it
	kind    byte     // zero, or that of the text only
}

// Kinds of text.
const (
	markdownItalic = iota
	markdownBold
	markdownStrike
	markdownLink
	markdownCode
	markdownAddress
)

// markdownRun is a number of * _ or ~ next to each other.
type markdownRun struct {
	piece, kind  int // which of them
	n, left      int // how many, and how many are not used yet
	begins, ends bool
}

type markdownOpen struct{ piece, runs int }

// inline returns the text of a paragraph as it is displayed.
func (p *markdown) inline(s string, base Style) (string, []Span) {
	p.pieces, p.open, p.runs = p.pieces[:0], p.open[:0], p.runs[:0]
	linked := 0           // so many of the open brackets have a link in them, so they are none
	var ticks map[int]int // where the last run of so many ` is
	begin := 0
	add := func(text string) {
		if text != "" {
			p.pieces = append(p.pieces, markdownPiece{text: text})
		}
	}
	for i := 0; i < len(s); {
		n := 1 // length of what is special
		piece := markdownPiece{}
		switch c := s[i]; c {
		default:
			i++
			continue
		case '\\':
			if !escaped(s[i:]) && !strings.HasPrefix(s[i:], "\\\n") {
				i++
				continue
			}
			n, piece.text = 2, s[i+1:i+2]
		case '\n':
			piece.text = " "
			if t := strings.TrimRight(s[begin:i], " "); len(t) < i-begin {
				if i-begin-len(t) > 1 {
					piece.text = "\n"
				}
				n += i - begin - len(t)
				i = begin + len(t)
			}
		case '`':
			for i+n < len(s) && s[i+n] == '`' {
				n++
			}
			if ticks == nil {
				ticks = map[int]int{}
				for at, k := 0, 0; ; {
					if at, k = backticks(s, at); k == 0 {
						break
					}
					ticks[k] = at
					at += k
				}
			}
			if ticks[n] <= i {
				i += n
				continue
			}
			end, k := backticks(s, i+n)
			for k != n {
				end, k = backticks(s, end+k)
			}
			end -= i + n
			code := strings.ReplaceAll(s[i+n:i+n+end], "\n", " ")
			if len(code) > 2 && code[0] == ' ' && code[len(code)-1] == ' ' && strings.TrimSpace(code) != "" {
				code = code[1 : len(code)-1]
			}
			n += end + n
			piece.text, piece.kind = code, markdownCode
		case '&':
			if piece.text, n = entity(s[i:]); n == 0 {
				i++
				continue
			}
		case '<':
			end := strings.IndexAny(s[i+1:], "<> \n")
			if end < 0 || s[i+1+end] != '>' || !isAddress(s[i+1:i+1+end]) {
				i++
				continue
			}
			n = end + 2
			piece.text, piece.kind = s[i+1:i+1+end], markdownLink
		case '!', '[':
			if c == '!' {
				if i+1 == len(s) || s[i+1] != '[' {
					i++
					continue
				}
				n = 2
			}
			add(s[begin:i])
			begin = i
			p.open = append(p.open, markdownOpen{len(p.pieces), len(p.runs)})
			piece.text = s[i : i+n]
		case ']':
			if len(p.open) == 0 {
				i++
				continue
			}
			o := p.open[len(p.open)-1]
			p.open = p.open[:len(p.open)-1]
			if len(p.open) < linked {
				linked = len(p.open)
				if p.pieces[o.piece].text == "[" {
					i++
					continue
				}
			}
			address, size := destination(s[i+1:])
			if size == 0 {
				i++
				continue
			}
			n += size
			add(s[begin:i])
			begin = i
			p.pair(o.runs)
			from := &p.pieces[o.piece]
			image := from.text == "!["
			from.text = ""
			from.on[markdownLink]++
			piece.off[markdownLink]++
			empty, rest := true, address // what is not in the text of the link
			for k, c := range p.pieces[o.piece+1:] {
				if empty = empty && c.text == "" && k < 100; k > 99 || !strings.HasPrefix(rest, c.text) { // the limit keeps this fast
					rest = " "
					break
				}
				rest = rest[len(c.text):]
			}
			if empty {
				piece.text, piece.kind = address, markdownLink
			} else if !image && rest != "" && address != "" && address[0] != '#' {
				piece.text, piece.kind = " ("+address+")", markdownAddress
			}
			if !image {
				linked = len(p.open)
			}
		case '*', '_', '~':
			for i+n < len(s) && s[i+n] == c {
				n++
			}
			add(s[begin:i])
			p.run(s, i, n)
			i += n
			begin = i
			continue
		}
		add(s[begin:i])
		p.pieces = append(p.pieces, piece)
		i += n
		begin = i
	}
	add(s[begin:])
	p.pair(0)
	return p.join(base)
}

// backticks returns where the next ones are from i on, and their number.
func backticks(s string, i int) (at, n int) {
	at = strings.IndexByte(s[i:], '`')
	if at < 0 {
		return len(s), 0
	}
	at += i
	for at+n < len(s) && s[at+n] == '`' {
		n++
	}
	return at, n
}

// isAddress reports whether s, which was in < and >, is one like https://go.dev or
// a@b.c.
func isAddress(s string) bool {
	word := func(s, others string) bool {
		return s != "" && strings.IndexFunc(s, func(r rune) bool {
			return (r < '0' || r > '9') && (r|0x20 < 'a' || r|0x20 > 'z') && !strings.ContainsRune(others, r)
		}) < 0
	}
	if name, host, ok := strings.Cut(s, "@"); ok && word(name, ".!#$%&'*+/=?^_`{|}~-") && word(host, ".-") {
		return true
	}
	scheme, _, ok := strings.Cut(s, ":")
	return ok && len(scheme) > 1 && len(scheme) < 33 && scheme[0] > '9' && word(scheme, "+.-")
}

// entity returns what one like &amp; that s begins with means, and its length.
func entity(s string) (string, int) {
	n := 1
	for n < min(len(s), 40) && (s[n] == '#' || s[n] >= '0' && s[n] <= '9' || s[n]|0x20 >= 'a' && s[n]|0x20 <= 'z') {
		n++
	}
	if n == len(s) || s[n] != ';' {
		return "", 0
	}
	s = s[:n+1]
	t := html.UnescapeString(s)
	if t == s || t == "\uFFFD" || len(t) > 1 && t[len(t)-1] == ';' { // the last is for &copyright;
		return "", 0
	}
	if strings.ContainsAny(t, "\t\r\n") {
		t = " " // in the source it would be no more than that, too
	}
	return t, len(s)
}

// escaped reports whether s begins with a backslash that is not shown.
func escaped(s string) bool {
	return len(s) > 1 && s[0] == '\\' && s[1] < utf8.RuneSelf && punctuation(rune(s[1]))
}

// unescape returns what an address in the source means.
func unescape(s string) string {
	if !strings.ContainsAny(s, "\\&") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if escaped(s[i:]) {
			i++
		} else if s[i] == '&' {
			if t, n := entity(s[i:]); n > 0 {
				b.WriteString(t)
				i += n - 1
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// visible writes blanks in an address other than spaces like %C2%A0. Many of them would
// hide that it goes on, and rows of spaces are never shown.
func visible(address string) string {
	if strings.IndexFunc(address, hides) < 0 {
		return address
	}
	var b strings.Builder
	for _, r := range address {
		if !hides(r) {
			b.WriteRune(r)
			continue
		}
		for _, c := range []byte(string(r)) {
			b.Write([]byte{'%', "0123456789ABCDEF"[c>>4], "0123456789ABCDEF"[c&15]})
		}
	}
	return b.String()
}

func hides(r rune) bool { return r != ' ' && unicode.IsSpace(r) || looksBlank(r) }

// looksBlank reports whether r is not a space, but looks like one.
func looksBlank(r rune) bool {
	switch r {
	case 0x115f, 0x2800, 0x13441, 0x13442, 0x1d159:
		return true
	}
	return false
}

// index returns where one of chars is in s, unless it is escaped.
func index(s, chars string) int {
	for i := 0; i < len(s); i++ {
		if escaped(s[i:]) {
			i++
		} else if strings.IndexByte(chars, s[i]) >= 0 {
			return i
		}
	}
	return -1
}

// destination returns the address in what comes after the text of a link, such as
// (https://go.dev "Go"), and the length of all of it.
func destination(s string) (address string, n int) {
	if s == "" || s[0] != '(' {
		return "", 0
	}
	i := 1
	skip := func() {
		for i < len(s) && (s[i] == ' ' || s[i] == '\n') {
			i++
		}
	}
	skip()
	begin := i
	if i < len(s) && s[i] == '<' {
		end := index(s[i+1:], "<>\n")
		if end < 0 || s[i+1+end] != '>' {
			return "", 0
		}
		address = s[i+1 : i+1+end]
		i += end + 2
	} else {
		for depth := 0; i < len(s) && s[i] > ' '; i++ {
			if escaped(s[i:]) {
				i++
			} else if s[i] == '(' {
				depth++
			} else if s[i] == ')' {
				depth--
			}
			if depth < 0 || depth > 9 { // the limit keeps this fast
				break
			}
		}
		address = s[begin:i]
	}
	end := i
	skip()
	if i > end && i < len(s) && strings.IndexByte("\"'(", s[i]) >= 0 { // a title
		ends, last := s[i:i+1], s[i]
		if last == '(' {
			ends, last = "()", ')'
		}
		k := index(s[i+1:], ends)
		if k < 0 || s[i+1+k] != last {
			return "", 0
		}
		i += k + 2
		skip()
	}
	if i == len(s) || s[i] != ')' {
		return "", 0
	}
	return visible(unescape(address)), i + 1
}

func punctuation(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }

// run adds the n characters like the one at s[i].
func (p *markdown) run(s string, i, n int) {
	before, after := ' ', ' '
	if i > 0 {
		before, _ = utf8.DecodeLastRuneInString(s[:i])
	}
	if i+n < len(s) {
		after, _ = utf8.DecodeRuneInString(s[i+n:])
	}
	begins := !unicode.IsSpace(after) && (!punctuation(after) || unicode.IsSpace(before) || punctuation(before))
	ends := !unicode.IsSpace(before) && (!punctuation(before) || unicode.IsSpace(after) || punctuation(after))
	kind := strings.IndexByte("*_~", s[i])
	switch kind {
	case 1:
		begins, ends = begins && (!ends || punctuation(before)), ends && (!begins || punctuation(after))
	case 2:
		begins, ends = begins && n == 2, ends && n == 2
	}
	p.runs = append(p.runs, markdownRun{len(p.pieces), kind, n, n, begins, ends})
	p.pieces = append(p.pieces, markdownPiece{text: s[i : i+n]})
}

// pair finds out which runs after the first from belong together, and forgets them.
func (p *markdown) pair(from int) {
	for i := range p.begun {
		p.begun[i] = p.begun[i][:0]
	}
	for i := from; i < len(p.runs); i++ {
		r := &p.runs[i]
		begun := &p.begun[r.kind]
		for r.ends && r.left > 0 {
			j := len(*begun) - 1
			for tries := 9; j >= 0; j-- { // the limit keeps this fast
				o := &p.runs[(*begun)[j]]
				if !(r.begins || o.ends) || (r.n+o.n)%3 != 0 || r.n%3 == 0 {
					break // unlike in *a**b**c*
				}
				if tries--; tries == 0 {
					j = 0
				}
			}
			if j < 0 {
				break
			}
			at := (*begun)[j]
			o := &p.runs[at]
			n, style := 1, markdownItalic
			if r.left > 1 && o.left > 1 {
				n, style = 2, markdownBold
			}
			if r.kind == 2 {
				style = markdownStrike
			}
			a, b := &p.pieces[o.piece], &p.pieces[r.piece]
			a.text, b.text = a.text[n:], b.text[n:]
			a.on[style]++
			b.off[style]++
			r.left -= n
			o.left -= n
			for k, all := range p.begun { // what began in between does not end
				for len(all) > 0 && (all[len(all)-1] > at || all[len(all)-1] == at && o.left == 0) {
					all = all[:len(all)-1]
				}
				p.begun[k] = all
			}
		}
		if r.begins && r.left > 0 {
			*begun = append(*begun, i)
		}
	}
	p.runs = p.runs[:from]
}

// join returns the text of all pieces and its styles.
func (p *markdown) join(base Style) (string, []Span) {
	var b strings.Builder
	var spans []Span
	var in [4]int32
	for i := range p.pieces {
		c := &p.pieces[i]
		for k := range in {
			in[k] -= c.off[k]
		}
		if c.text != "" {
			st := base
			for k, a := range [...]Attr{Italic, Bold, Strike} {
				if in[k] > 0 {
					st.Attr |= a
				}
			}
			v := View{base: st}
			if in[markdownLink] > 0 || c.kind == markdownLink {
				v.base = v.mix(either(p.Link, Style{Attr: Underline}))
			}
			switch c.kind {
			case markdownCode:
				v.base = v.mix(p.codeStyle())
			case markdownAddress:
				v.base = v.mix(p.lineStyle())
			}
			from := b.Len()
			b.WriteString(c.text)
			if n := len(spans); n > 0 && spans[n-1].To == from && spans[n-1].Style == v.base {
				spans[n-1].To = b.Len()
			} else if v.base != (Style{}) {
				spans = append(spans, Span{from, b.Len(), v.base})
			}
		}
		for k := range in {
			in[k] += c.on[k]
		}
	}
	return b.String(), spans
}
