package ktui

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// List is a scrolling list with a cursor. Only visible rows are drawn, so it can
// be of any length.
type List struct {
	Cursor int   // the current row, limited to those there were at the last Draw
	Sel    Style // of the current row, zero means Reverse
	Height int   // lines per row, 0 means 1

	top, n int
	view   View
}

// Draw calls row to draw each visible one of n rows. A scrollbar appears if not
// all of them fit.
func (l *List) Draw(v View, n int, row func(v View, i int)) {
	l.n, l.view = n, v
	l.Move(0)
	h, fit := l.rows(v.H)
	l.top = max(min(l.top, l.Cursor, n-fit), l.Cursor-fit+1, 0)
	if n > fit && v.W > 1 {
		bar := v.CutRight(1)
		bar.Scrollbar(l.top, fit, n)
	}
	sel := l.Sel
	if sel == (Style{}) {
		sel.Attr = Reverse
	}
	for k := 0; k < fit && l.top+k < n; k++ {
		r := v.Sub(0, k*h, v.W, h)
		if l.top+k == l.Cursor {
			r = r.Paint(sel)
		}
		row(r, l.top+k)
	}
}

// rows returns the height of a row and how many fit into h lines.
func (l *List) rows(h int) (height, fit int) {
	height = max(l.Height, 1)
	fit = h / height
	if fit == 0 && h > 0 {
		return h, 1
	}
	return height, fit
}

// Move moves the cursor by d rows, stopping at either end.
func (l *List) Move(d int) {
	d = max(min(d, l.n), -l.n) // so that the sum cannot overflow
	l.Cursor = max(min(l.Cursor+d, l.n-1), 0)
}

// Handle processes the arrow, paging, Home and End keys, the mouse wheel, and
// clicks on rows.
func (l *List) Handle(ev Event) bool {
	h, fit := l.rows(l.view.H)
	page := max(fit-1, 1)
	if ev.Kind == EventMouse {
		_, y, ok := l.view.Hit(ev)
		switch {
		case !ok:
			return false
		case ev.Key == MouseLeft && y/h < fit && y/h < l.n-l.top:
			l.Cursor = l.top + y/h
			return true
		}
		page = 3
	}
	switch ev.Key {
	case KeyUp:
		l.Move(-1)
	case KeyDown:
		l.Move(1)
	case KeyPgUp, WheelUp:
		l.Move(-page)
	case KeyPgDn, WheelDown:
		l.Move(page)
	case KeyHome:
		l.Move(-l.n)
	case KeyEnd:
		l.Move(l.n)
	default:
		return false
	}
	return true
}

// Scrollbar fills v, which should be a column, to show that the rows from top on
// are visible out of total, where visible is their number.
func (v View) Scrollbar(top, visible, total int) {
	size, at := v.H, 0
	if hidden := total - visible; hidden > 0 && visible > 0 {
		size = max(min(int(float64(v.H)*float64(visible)/float64(total)+0.5), v.H-1), 1)
		at = int(float64(v.H-size)*float64(min(max(top, 0), hidden))/float64(hidden) + 0.5)
	}
	for y := 0; y < v.H; y++ {
		if y >= at && y < at+size {
			v.Set(0, y, Style{}, '┃')
		} else {
			v.Set(0, y, Style{Attr: Dim}, '│')
		}
	}
}

// Column describes a column of a [Table].
type Column struct {
	Title string
	Width int  // 0 means an equal share of the space that is left
	Right bool // align the title to the right
}

// Table is a [List] whose rows are divided into columns below a header.
type Table struct {
	List
	Cols []Column
	Head Style // of the header, zero means Bold
}

// Draw calls cell to draw each visible cell of n rows.
func (t *Table) Draw(v View, n int, cell func(v View, row, col int)) {
	head := v.CutTop(1)
	if _, fit := t.rows(v.H); n > fit && v.W > 1 {
		head.CutRight(1) // where the list has its scrollbar
	}
	style := t.Head
	if style == (Style{}) {
		style.Attr = Bold
	}
	t.each(head.Paint(style), func(c View, col int) {
		if t.Cols[col].Right {
			c.PrintRight(0, Style{}, t.Cols[col].Title)
		} else {
			c.Print(0, 0, Style{}, t.Cols[col].Title)
		}
	})
	t.List.Draw(v, n, func(r View, row int) {
		t.each(r, func(c View, col int) { cell(c, row, col) })
	})
}

// each cuts a row into columns separated by one blank.
func (t *Table) each(row View, f func(v View, col int)) {
	left, flexible := row.W-len(t.Cols)+1, 0
	for i := range t.Cols {
		left -= t.Cols[i].Width
		if t.Cols[i].Width == 0 {
			flexible++
		}
	}
	for i := range t.Cols {
		w := t.Cols[i].Width
		if w == 0 {
			w = max(left, 0) / flexible
			left -= w
			flexible--
		}
		f(row.CutLeft(w), i)
		row.CutLeft(1)
	}
}

// Picker is a [List] with a title and a filter. Typing / starts filtering, Enter
// returns to the list and Esc removes the filter. Matching is fuzzy and the best
// matches come first.
//
// Unlike other widgets it is told about its data only when that changes, by means
// of Update, because filtering a lot of items takes time.
type Picker struct {
	Title  string
	Items  string // what to call the items in the status line, such as "files"
	List   List   // of the matching items
	Filter Input
	Typing bool // whether keys go to the filter

	Match   func(pattern, text string) (score int, ok bool) // nil means Fuzzy
	InOrder bool                                            // do not sort by score

	hits     []hit
	filtered string // what hits is about
	n        int
	text     func(i int) string
}

type hit struct{ item, score int }

// Update sets the number of items and the function that returns the text of one.
// Call it before the first Draw and at once whenever the items change.
func (p *Picker) Update(n int, text func(i int) string) {
	p.n, p.text = n, text
	p.refilter()
}

// Draw shows the matching items: their text, or if row is set, whatever it draws.
func (p *Picker) Draw(v View, row func(v View, i int)) {
	p.sync()
	head := v.CutTop(1)
	if p.Typing || p.Filter.Text != "" {
		head.CutLeft(2).Print(0, 0, Style{Attr: Bold}, "/")
		p.Filter.Draw(head, p.Typing)
	} else {
		head.Print(0, 0, Style{Attr: Bold}, p.Title)
	}
	status, x := v.CutTop(1), 0
	items := p.Items
	if items == "" {
		items = "items"
	}
	if p.Filter.Text != "" {
		x = status.number(0, Style{Attr: Dim}, len(p.hits))
		x = status.Print(x, 0, Style{Attr: Dim}, " of ")
	}
	x = status.number(x, Style{Attr: Dim}, p.n)
	status.Print(x+1, 0, Style{Attr: Dim}, items)

	p.List.Draw(v, p.matches(), func(v View, i int) {
		i = p.item(i)
		switch {
		case row != nil:
			row(v, i)
		case p.Match != nil:
			v.PrintFit(0, 0, Style{}, p.text(i))
		default:
			v.PrintMatch(0, 0, Style{}, Style{Attr: Underline | Bold}, p.text(i), p.Filter.Text)
		}
	})
}

// number prints n without an allocation, and returns where it ends.
func (v View) number(x int, st Style, n int) int {
	if n = max(n, 0); n > 9 {
		x = v.number(x, st, n/10)
	}
	return v.Print(x, 0, st, "0123456789"[n%10:n%10+1])
}

// sync accounts for the program having changed the filter.
func (p *Picker) sync() {
	if p.Filter.Text != p.filtered {
		p.refilter()
	}
}

func (p *Picker) refilter() {
	p.hits, p.filtered = p.hits[:0], p.Filter.Text
	if p.Filter.Text == "" {
		p.List.n = p.n
		p.List.Move(0)
		return
	}
	match := p.Match
	if match == nil {
		match = Fuzzy
	}
	for i := 0; i < p.n; i++ {
		if score, ok := match(p.Filter.Text, p.text(i)); ok {
			p.hits = append(p.hits, hit{i, score})
		}
	}
	if !p.InOrder {
		slices.SortStableFunc(p.hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	}
	p.List.n = len(p.hits)
	p.List.Move(0)
}

func (p *Picker) matches() int {
	if p.Filter.Text == "" {
		return p.n
	}
	return len(p.hits)
}

func (p *Picker) item(i int) int {
	if p.Filter.Text == "" {
		return i
	}
	return p.hits[i].item
}

// Index returns the item that the cursor is on, or -1 if nothing matches.
func (p *Picker) Index() int {
	p.sync()
	if i := p.List.Cursor; i >= 0 && i < p.matches() {
		return p.item(i)
	}
	return -1
}

// Handle processes the keys of the filter and the list. It leaves Enter to the
// caller unless a filter is being typed.
func (p *Picker) Handle(ev Event) bool {
	p.sync()
	if p.Typing {
		switch ev.Key {
		case KeyEnter:
			p.Typing = false
			return true
		case KeyUp, KeyDown, KeyPgUp, KeyPgDn:
			return p.List.Handle(ev)
		case KeyEsc:
		default:
			before := p.Filter.Text
			used := p.Filter.Handle(ev)
			if p.Filter.Text != before {
				p.List.Cursor = 0
				p.refilter()
			}
			return used || p.List.Handle(ev)
		}
	}
	switch {
	case ev.Key == '/':
		p.Typing = true
	case ev.Key == KeyEsc && (p.Typing || p.Filter.Text != ""):
		p.Typing = false
		p.List.Cursor = max(p.Index(), 0) // stay on the same item
		p.Filter.Text, p.Filter.Pos = "", 0
		p.refilter()
	default:
		return p.List.Handle(ev)
	}
	return true
}

// Fuzzy reports whether the characters of pattern appear in s in that order,
// ignoring case. The score is higher the better they match: best is a run of
// characters at the beginning, then at the beginning of a word, then anywhere.
func Fuzzy(pattern, s string) (score int, ok bool) { return fuzzy(pattern, s, nil) }

// fuzzy also calls hit with the offsets into s of the characters that matched.
func fuzzy(pattern, s string, hit func(i int)) (score int, ok bool) {
	if pattern == "" {
		return 0, true
	}
	length := min(utf8.RuneCountInString(s), 99) // prefer short texts
	// Look for the pattern as a whole first.
	best, at := 0, -1
	prev := ' '
	for i, r := range s {
		if n := foldPrefix(s[i:], pattern); n > 0 {
			score := 1000
			switch {
			case i == 0:
				score = 3000
			case boundary(prev, r):
				score = 2000
			}
			if score > best {
				best, at = score, i
			}
		}
		prev = r
	}
	if at >= 0 {
		if hit != nil {
			for i := range s[at : at+foldPrefix(s[at:], pattern)] {
				hit(at + i)
			}
		}
		return best - length, true
	}
	want, n := utf8.DecodeRuneInString(pattern)
	last := -2
	pos := 0
	prev = ' '
	for i, r := range s {
		if fold(r) == fold(want) {
			score += 5
			if last == pos-1 {
				score += 10
			}
			if boundary(prev, r) {
				score += 15
			}
			last = pos
			if hit != nil {
				hit(i)
			}
			if pattern = pattern[n:]; pattern == "" {
				return min(score, 900) - length, true
			}
			want, n = utf8.DecodeRuneInString(pattern)
		}
		prev = r
		pos++
	}
	return 0, false
}

// foldPrefix returns the length of the prefix of s that equals pattern when
// ignoring case, or 0.
func foldPrefix(s, pattern string) int {
	i := 0
	for _, p := range pattern {
		r, n := utf8.DecodeRuneInString(s[i:])
		if n == 0 || fold(r) != fold(p) {
			return 0
		}
		i += n
	}
	return i
}

func fold(r rune) rune {
	if r >= utf8.RuneSelf {
		// Some letters have more than two forms, so take the first of all.
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < r {
				r = f
			}
		}
	}
	if r >= 'A' && r <= 'Z' {
		r += 'a' - 'A'
	}
	return r
}

// boundary reports whether a word begins between two characters.
func boundary(prev, r rune) bool {
	return !wordRune(prev) && wordRune(r) || unicode.IsLower(prev) && unicode.IsUpper(r)
}

// PrintMatch is like Print, but draws the characters that match a [Fuzzy]
// pattern in the style matched.
func (v View) PrintMatch(x, y int, st, matched Style, s, pattern string) int {
	if _, ok := Fuzzy(pattern, s); !ok || pattern == "" {
		return v.Print(x, y, st, s)
	}
	done := 0
	fuzzy(pattern, s, func(i int) {
		if i < done {
			return
		}
		at := done
		_, n, _ := next(s[at:])
		for at+n <= i { // the match may be in the middle of a character
			at += n
			_, n, _ = next(s[at:])
		}
		x = v.Print(x, y, st, s[done:at])
		x = v.Print(x, y, matched, s[at:at+n])
		done = at + n
	})
	return v.Print(x, y, st, s[done:])
}

// Node is an entry of a [Tree].
type Node struct {
	Text string
	Kids []*Node
	Open bool // whether the kids are shown
	Data any  // for use by the program
}

// Tree shows nodes that can be opened and closed. The cursor stays on its node when
// others come and go, or on the one that it is hidden in. Drawing takes time in
// proportion to the number of nodes that are not hidden in closed ones, even if they
// are out of sight.
type Tree struct {
	List

	// Row, if set, draws a node in place of its Text.
	Row func(v View, n *Node)

	roots []*Node
	rows  []treeRow
	shown []*Node // in the rows on the screen
	cur   []*Node // what the cursor was on, and what that was in
	at    int     // and in which row
}

type treeRow struct {
	node   *Node
	depth  int
	parent int    // row number, or -1
	last   uint64 // bit d is set if the ancestor at depth d is the last kid
}

// Draw shows the roots and what is below them. Each node must occur only once.
func (t *Tree) Draw(v View, roots []*Node) {
	t.roots = roots
	t.build()
	clear(t.shown)
	t.shown = t.shown[:0]
	t.List.Draw(v, len(t.rows), func(v View, i int) {
		r, x := t.rows[i], 0
		t.shown = append(t.shown, r.node)
		line := Style{Attr: Dim}
		for d := 1; d <= r.depth && x < v.W; d++ {
			g := "│ "
			switch last := r.last>>min(d, 63)&1 != 0; {
			case d == r.depth && last:
				g = "╰ "
			case d == r.depth:
				g = "├ "
			case last:
				g = "  "
			}
			x = v.Print(x, 0, line, g)
		}
		mark := "  "
		if len(r.node.Kids) > 0 {
			mark = "▸ "
			if r.node.Open {
				mark = "▾ "
			}
		}
		x = v.Print(x, 0, line, mark)
		if t.Row != nil {
			v.CutLeft(x)
			t.Row(v, r.node)
		} else {
			v.Print(x, 0, Style{}, r.node.Text)
		}
	})
	t.remember()
}

func (t *Tree) remember() {
	clear(t.cur)
	t.cur, t.at = t.cur[:0], t.Cursor
	for i := t.Cursor; i >= 0 && i < len(t.rows); i = t.rows[i].parent {
		t.cur = append(t.cur, t.rows[i].node)
	}
}

// build lists the visible nodes in order.
func (t *Tree) build() {
	clear(t.rows)
	t.rows = t.rows[:0]
	t.add(t.roots, 0, -1, 0)
	t.n = len(t.rows)
	if t.Cursor == t.at && len(t.cur) > 0 && t.Current() != t.cur[0] {
		for _, n := range t.cur {
			if t.goTo(n) {
				break
			}
		}
	}
}

// goTo puts the cursor on a node if it is visible.
func (t *Tree) goTo(n *Node) bool {
	for i := range t.rows {
		if t.rows[i].node == n {
			t.Cursor = i
			return true
		}
	}
	return false
}

func (t *Tree) add(nodes []*Node, depth, parent int, last uint64) {
	for i, n := range nodes {
		l := last
		if i == len(nodes)-1 {
			l |= 1 << min(depth, 63)
		}
		t.rows = append(t.rows, treeRow{n, depth, parent, l})
		if n.Open {
			t.add(n.Kids, depth+1, len(t.rows)-1, l)
		}
	}
}

// Current returns the node that the cursor is on, or nil if there are none.
func (t *Tree) Current() *Node {
	if t.Cursor < 0 || t.Cursor >= len(t.rows) {
		return nil
	}
	return t.rows[t.Cursor].node
}

// Handle processes the keys of a list, and Right, Left and Space to open and
// close nodes. A click on the current node does that, too. It leaves Enter to
// the caller.
func (t *Tree) Handle(ev Event) bool {
	if ev.Key == 0 {
		return false
	}
	var clicked *Node // going by what is on the screen
	if _, y, ok := t.view.Hit(ev); ok && ev.Key == MouseLeft {
		h, _ := t.List.rows(t.view.H)
		if y/h < len(t.shown) {
			clicked = t.shown[y/h]
		}
	}
	t.build() // there may have been changes since
	defer t.remember()
	if ev.Key == MouseLeft {
		if clicked == nil {
			return false
		}
		if clicked == t.Current() {
			clicked.Open = !clicked.Open && len(clicked.Kids) > 0
			return true
		}
		t.goTo(clicked)
		return true
	}
	n := t.Current()
	if n == nil {
		return t.List.Handle(ev)
	}
	switch ev.Key {
	case KeyRight:
		if n.Open && len(n.Kids) > 0 {
			t.Cursor++
		} else {
			n.Open = len(n.Kids) > 0
		}
		return true
	case KeyLeft:
		if n.Open && len(n.Kids) > 0 {
			n.Open = false
		} else if p := t.rows[t.Cursor].parent; p >= 0 {
			t.Cursor = p
		}
		return true
	case ' ':
		n.Open = !n.Open && len(n.Kids) > 0
		return true
	}
	return t.List.Handle(ev)
}

// FilePicker lets the user walk through directories and choose a file.
type FilePicker struct {
	Dir    string   // the directory shown, "" is the current one
	Ext    []string // endings that can be picked such as ".go", none means any
	Dirs   bool     // pick directories, with Space, instead of files
	Hidden bool     // show names that begin with a dot

	// Picked is set by Handle when the user picks something, clear it yourself.
	// Files are not opened: it may be a device or a named pipe.
	Picked string
	Err    error // why the directory could not be read

	List
	entries []file
	title   string
	loaded  bool
	dir     string // what entries is about
	hidden  bool
}

type file struct {
	os.DirEntry
	seen             bool // the rest is known, which is for what has been visible
	dir              bool
	name, size, date string
}

// Reload reads the directory again. The cursor stays on the same name.
func (f *FilePicker) Reload() {
	name := ""
	if f.dir == f.Dir && f.Cursor >= 0 && f.Cursor < len(f.entries) {
		name = f.entries[f.Cursor].Name()
	}
	f.loaded, f.dir, f.hidden = true, f.Dir, f.Hidden
	f.title = reveal(f.path(""))
	all, err := os.ReadDir(filepath.Clean(f.Dir)) // as path sees it, if there is a .. after a link
	f.entries, f.Err = nil, err
	for _, e := range all {
		if f.Hidden || e.Name()[0] != '.' {
			f.entries = append(f.entries, file{DirEntry: e})
		}
	}
	slices.SortStableFunc(f.entries, func(a, b file) int {
		switch {
		case a.IsDir() == b.IsDir():
			return 0
		case a.IsDir():
			return -1
		}
		return 1
	})
	f.n = len(f.entries)
	f.goTo(name)
}

func (f *FilePicker) goTo(name string) {
	for i, e := range f.entries {
		if e.Name() == name {
			f.Cursor = i
		}
	}
	f.Move(0)
}

func (f *FilePicker) load() {
	if !f.loaded || f.dir != f.Dir || f.hidden != f.Hidden {
		if f.loaded && f.dir != f.Dir {
			f.Cursor = 0
		}
		f.Reload()
	}
}

// Draw shows the directory with names, sizes and dates.
func (f *FilePicker) Draw(v View) {
	f.load()
	head := v.CutTop(1)
	head.Print(0, 0, Style{Attr: Bold}, f.title)
	if f.Err != nil {
		v.Text(Style{Fg: Red}, f.Err.Error(), 0)
		return
	}
	f.List.Draw(v, len(f.entries), func(v View, i int) {
		e := &f.entries[i]
		if !e.seen {
			e.seen, e.dir, e.name = true, f.isDir(i), reveal(e.Name())
			if e.dir {
				e.name += "/"
			}
			if info, err := e.Info(); err == nil {
				e.date = info.ModTime().Format("2006-01-02")
				if !e.IsDir() {
					e.size = byteSize(info.Size())
				}
			}
		}
		if v.W > 40 && e.date != "" {
			v.CutRight(12).PrintRight(0, Style{Attr: Dim}, e.date)
			v.CutRight(9).PrintRight(0, Style{Attr: Dim}, e.size)
		}
		st := Style{}
		switch {
		case e.dir:
			st.Attr = Bold
		case !f.allowed(e.Name()):
			st.Attr = Dim
		}
		v.PrintFit(0, 0, st, e.name)
	})
}

// reveal puts U+FFFD in place of invisible characters. Names of files may come from
// anyone, and different ones should not look the same. Spaces of any kind remain, since
// macOS and Japanese keyboards put them in names.
func reveal(name string) string {
	last := rune(0) // that is visible
	return strings.Map(func(r rune) rune {
		switch {
		case r < ' ', looksBlank(r):
		case RuneWidth(r) > 0:
			last = r
			return r
		case last == 0, !joins(r), r == 0x34f:
		case r == 0x200c, r == 0x200d, r >= 0xfe00 && r <= 0xfe0f:
			if last >= 0x600 && last < 0x1100 || pictographic(last) { // they do have an effect there
				return r
			}
		case r < 0xe0000, last == 0x1f3f4: // tags belong to that flag
			return r
		}
		return utf8.RuneError
	}, name)
}

// path returns the path of an entry, or of the directory itself.
func (f *FilePicker) path(name string) string {
	p := filepath.Join(f.Dir, name)
	if p == "" || p == "." || p == ".." || strings.HasPrefix(p, "../") {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
	}
	if strings.HasPrefix(p, "-") {
		return "./" + p // so that no command takes it for an option
	}
	return p
}

// isDir also looks behind symbolic links.
func (f *FilePicker) isDir(i int) bool {
	e := f.entries[i]
	if e.Type()&os.ModeSymlink == 0 {
		return e.IsDir()
	}
	info, err := os.Stat(f.path(e.Name()))
	return err == nil && info.IsDir()
}

func (f *FilePicker) allowed(name string) bool {
	return !f.Dirs && (len(f.Ext) == 0 || slices.ContainsFunc(f.Ext, func(ext string) bool {
		return len(name) >= len(ext) && strings.EqualFold(name[len(name)-len(ext):], ext)
	}))
}

// Path returns the path of the entry that the cursor is on, or "".
func (f *FilePicker) Path() string {
	f.load()
	if f.Cursor < 0 || f.Cursor >= len(f.entries) {
		return ""
	}
	return f.path(f.entries[f.Cursor].Name())
}

// Handle processes the keys of a list, Right or Enter to open a directory,
// Enter to pick a file, and Left or Backspace to go to the parent directory.
func (f *FilePicker) Handle(ev Event) bool {
	f.load()
	path := f.Path()
	switch ev.Key {
	case KeyEnter, KeyRight:
		switch {
		case path == "":
		case f.isDir(f.Cursor):
			f.Dir, f.Cursor = path, 0
			f.Reload()
		case ev.Key == KeyEnter && f.allowed(path):
			f.Picked = path
		}
	case ' ':
		if !f.Dirs || path == "" || !f.isDir(f.Cursor) {
			return false
		}
		f.Picked = path
	case KeyLeft, KeyBackspace:
		child := f.path("")
		if abs, err := filepath.Abs(child); err == nil {
			child = abs
		}
		f.Dir, f.Cursor = filepath.Dir(child), 0
		f.Reload()
		f.goTo(filepath.Base(child))
	default:
		return f.List.Handle(ev)
	}
	return true
}

func byteSize(n int64) string {
	if n < 1000 {
		return strconv.FormatInt(n, 10) + " B"
	}
	f, unit := float64(n), 0
	for f >= 999.5 && unit < 6 {
		f /= 1000
		unit++
	}
	digits := 0
	if f < 9.95 {
		digits = 1
	}
	return strconv.FormatFloat(f, 'f', digits, 64) + " " + " kMGTPE"[unit:unit+1] + "B"
}
