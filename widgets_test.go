package ktui

import (
	"errors"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func snapshot(t *testing.T, s *Screen, want string) {
	t.Helper()
	if got, want := strings.TrimRight(s.String(), "\n"), strings.Trim(want, "\n"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func key(k Key) Event { return Event{Kind: EventKey, Key: k} }

func TestLayout(t *testing.T) {
	s := NewScreen(20, 5)
	v := s.View()
	v.CutTop(1).PrintCenter(0, Style{}, "title")
	v.CutBottom(1).PrintRight(0, Style{}, "end")
	v.CutLeft(6).Box(Square, Style{}, "").Print(0, 0, Style{}, "too long")
	v.Col(1, 2).Box(Rounded, Style{}, "a long one")
	v.CutTop(100).Col(0, 2).Print(-1, 1, Style{}, "xyz")
	if v.H != 0 {
		t.Error("CutTop left", v.H)
	}
	snapshot(t, s, `
       title
┌────┐       ╭─ a ─╮
│too │yz     │     │
└────┘       ╰─────╯
                 end`)
	View{}.Print(0, 0, Style{}, "nothing")
	View{}.Paint(Style{}).Box(Rounded, Style{}, "x").Gauge(Style{}, 1)
	View{}.Text(Style{}, "some text", 0)
	View{}.Spark(Style{}, []float64{1}, 0)
}

func TestGrid(t *testing.T) {
	s := NewScreen(7, 5)
	v := s.View()
	for i := 0; i < 3; i++ {
		v.Row(i, 3).Col(i, 3).Paint(Style{Attr: Reverse}).Print(0, 0, Style{}, string(rune('a'+i)))
	}
	v.Center(3, 1).Print(0, 0, Style{}, "mid")
	snapshot(t, s, "a\n  b\n  mid\n    c")
}

func TestPaint(t *testing.T) {
	s := NewScreen(3, 1)
	v := s.View().Paint(Style{Fg: Red, Bg: Blue, Attr: Bold})
	v.Print(0, 0, Style{Fg: Green, Attr: Dim}, "x")
	if got, want := s.back[0].Style, (Style{Green, Blue, Bold | Dim}); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
	if got, want := s.back[1], (cell{0, Style{Bg: Blue}}); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestList(t *testing.T) {
	s := NewScreen(6, 3)
	var l List
	draw := func(n int) {
		s.Clear()
		l.Draw(s.View(), n, func(v View, i int) {
			mark := " "
			if i == l.Cursor {
				mark = ">"
			}
			v.Print(v.Print(0, 0, Style{}, mark), 0, Style{}, string(rune('a'+i)))
		})
	}
	draw(9)
	for i := 0; i < 4; i++ {
		l.Handle(key(KeyDown))
	}
	draw(9)
	snapshot(t, s, " c   │\n d   ┃\n>e   │")
	l.Handle(Event{Kind: EventMouse, Key: MouseLeft, X: 1, Y: 0})
	draw(9)
	snapshot(t, s, ">c   │\n d   ┃\n e   │")
	l.Handle(key(KeyEnd))
	draw(9)
	snapshot(t, s, " g   │\n h   │\n>i   ┃")
	l.Move(math.MinInt)
	l.Move(1)
	l.Move(math.MaxInt)
	if l.Cursor != 8 {
		t.Error("cursor at", l.Cursor)
	}
	draw(2) // the data shrank
	snapshot(t, s, " a\n>b")
	draw(0)
	if l.Cursor != 0 || l.Handle(key('x')) || l.Handle(Event{Kind: EventMouse, Key: WheelUp, X: 9}) {
		t.Error("bad state after empty list")
	}
}

func TestTable(t *testing.T) {
	s := NewScreen(16, 3)
	tb := Table{Cols: []Column{{Title: "NAME"}, {Title: "N", Width: 3, Right: true}, {Title: "X"}}}
	tb.Draw(s.View(), 2, func(v View, row, col int) {
		if col == 1 {
			v.PrintRight(0, Style{}, "42")
		} else {
			v.Print(0, 0, Style{}, "overflowing")
		}
	})
	snapshot(t, s, "NAME    N X\noverf  42 overfl\noverf  42 overfl")
}

func TestInputField(t *testing.T) {
	s := NewScreen(6, 1)
	var in Input
	step := func(ev Event, text string, pos int) {
		t.Helper()
		if !in.Handle(ev) || in.Text != text || in.Pos != pos {
			t.Errorf("%v: got %q %d, want %q %d", ev.Key, in.Text, in.Pos, text, pos)
		}
		s.Clear()
		in.Draw(s.View(), true)
		if s.curY != 0 {
			t.Errorf("%v: cursor not visible", ev.Key)
		}
	}
	step(Event{Kind: EventPaste, Text: "one\ntwo"}, "one two", 7)
	snapshot(t, s, "e two")
	step(key(Ctrl|'w'), "one ", 4)
	step(key('é'), "one é", 6)
	step(key(KeyLeft), "one é", 4)
	step(key(KeyBackspace), "oneé", 3)
	step(key(Alt|'b'), "oneé", 0)
	step(key(KeyDelete), "neé", 0)
	step(key(KeyEnd), "neé", 4)
	step(Event{Kind: EventPaste, Text: "👩‍👩‍👧‍👦"}, "neé👩‍👩‍👧‍👦", 29)
	step(key(KeyBackspace), "neé", 4)
	step(Event{Kind: EventMouse, Key: MouseLeft, X: 1}, "neé", 1)
	step(key(Ctrl|'k'), "n", 1)
	step(Event{Kind: EventPaste, Text: " to, be"}, "n to, be", 8)
	step(key(KeyHome), "n to, be", 0)
	step(key(Ctrl|KeyRight), "n to, be", 1)
	step(key(Alt|'d'), "n, be", 1)
	step(key(KeyRight), "n, be", 2)
	step(key(Ctrl|'k'), "n,", 2)
	step(key(KeyRight), "n,", 2)
	step(key(Ctrl|'u'), "", 0)
	for _, k := range []Key{KeyEnter, KeyTab, KeyEsc, Ctrl | 'c', Alt | 'x'} {
		if in.Handle(key(k)) {
			t.Error("handled", k)
		}
	}
	in = Input{Text: "sécret", Pos: 99, Mask: '•'}
	s.Clear()
	in.Draw(s.View(), true)
	snapshot(t, s, "•••••")
}

func TestCharts(t *testing.T) {
	s := NewScreen(4, 3)
	v := s.View()
	v.CutBottom(1).Gauge(Style{}, 0.4)
	v.Spark(Style{}, []float64{9, 0, 0.5, 1, 2}, 0)
	snapshot(t, s, "   █\n ▄██\n█▋")
}

// TestNoAllocs covers a whole frame: drawing, diffing and encoding.
func TestNoAllocs(t *testing.T) {
	s := NewScreen(120, 40)
	tb := Table{Cols: []Column{{Title: "A"}, {Title: "B", Width: 20}}}
	out := make([]byte, 0, 1<<16)
	i := 0
	secret, empty, long := Input{Mask: '•', Text: "secret"}, Input{Mask: '•', Hint: "password"}, TextArea{Text: strings.Repeat("some 世界 text\n", 99), Numbers: true}
	picker, files, pager := Picker{}, FilePicker{Dir: "testdata/fuzz"}, Pager{Page: 1234}
	picker.Update(5000, func(i int) string { return "item 世界" })
	picker.Filter.Set("im")
	pager.Bounds(50000)
	n := testing.AllocsPerRun(100, func() {
		i++
		s.Clear()
		v := s.View()
		in := v.CutLeft(60).Box(Rounded, Style{Fg: Red}, "title")
		in.Text(Style{}, "some 世界 text to wrap e\u0301", 0)
		picker.Draw(in.CutBottom(6), nil)
		files.Draw(in.CutBottom(5))
		pager.Draw(in.CutBottom(1))
		secret.Draw(in.CutBottom(1), false)
		empty.Draw(in.CutBottom(1), true)
		in.Set(0, 0, Style{}, '世')
		long.Draw(in.CutBottom(9), true)
		in.CutBottom(1).Gauge(Style{}, float64(i%10)/10)
		tb.Move(1)
		tb.Draw(v, 1000, func(v View, row, col int) { v.Print(i%7, 0, Style{Fg: RGB(uint32(row))}, "cell") })
		out = s.Render(out[:0])
	})
	if n != 0 {
		t.Errorf("%v allocations per frame", n)
	}
}

func press1(h func(Event) bool, keys ...Key) {
	for _, k := range keys {
		h(key(k))
	}
}

func TestTextArea(t *testing.T) {
	s := NewScreen(10, 4)
	ta := TextArea{Numbers: true}
	show := func(want string, x, y int) {
		t.Helper()
		s.Clear()
		ta.Draw(s.View(), true)
		snapshot(t, s, want)
		if s.curX != x || s.curY != y {
			t.Errorf("cursor at %d,%d, want %d,%d", s.curX, s.curY, x, y)
		}
	}
	for _, r := range "one two three" {
		ta.Handle(key(Key(r)))
	}
	press1(ta.Handle, KeyEnter, 'x', KeyEnter)
	show("1 one two\n  three\n2 x\n3", 2, 3)
	press1(ta.Handle, KeyUp, KeyUp)
	show("1 one two\n  three\n2 x\n3", 2, 1)
	press1(ta.Handle, KeyEnd, KeyUp)
	show("1 one two\n  three\n2 x\n3", 7, 0)
	press1(ta.Handle, KeyDown, KeyDown, KeyDown) // the column is kept across the short line
	if ta.Pos != len(ta.Text) {
		t.Error("cursor at", ta.Pos)
	}
	press1(ta.Handle, KeyUp, KeyHome, KeyBackspace)
	show("1 one two\n  threex\n2", 7, 1)

	ta.Handle(Event{Kind: EventMouse, Key: MouseLeft, X: 6, Y: 0})
	ta.Handle(Event{Kind: EventMouse, Key: MouseDrag, X: 4, Y: 1})
	if got := ta.Selected(); got != "two th" {
		t.Errorf("selected %q", got)
	}
	press1(ta.Handle, 'X')
	show("1 one\n  Xreex\n2", 3, 1)

	press1(ta.Handle, Ctrl|'g')
	if ta.Selected() != ta.Text {
		t.Error("not all selected")
	}
	press1(ta.Handle, KeyLeft) // collapses the selection
	if ta.Pos != 0 || ta.Selected() != "" {
		t.Error("selection did not collapse")
	}
	press1(ta.Handle, Alt|'c', Shift|KeyRight, KeyBackspace)
	if ta.Text != "OneXreex\n" {
		t.Errorf("%q", ta.Text)
	}
	press1(ta.Handle, KeyLeft, Ctrl|'t', Alt|'u', Ctrl|KeyEnd, Ctrl|'u')
	if ta.Text != "OenXREEX" {
		t.Errorf("%q", ta.Text)
	}
	ta.Limit = 10
	ta.Handle(Event{Kind: EventPaste, Text: "abcdef"})
	if ta.Text != "OenXREEXab" {
		t.Errorf("%q", ta.Text)
	}
	if line, col := ta.Cursor(); line != 0 || col != 10 {
		t.Error(line, col)
	}
}

func TestInputExtras(t *testing.T) {
	s := NewScreen(12, 1)
	in := Input{Suggest: []string{"apple", "Apricot", "banana"}, Check: func(s string) error {
		if s == "" {
			return errors.New("empty")
		}
		return nil
	}}
	press1(in.Handle, 'a', 'p')
	in.Draw(s.View(), true)
	snapshot(t, s, "apple")
	press1(in.Handle, KeyDown)
	in.Draw(s.View(), true)
	snapshot(t, s, "apricot")
	press1(in.Handle, KeyTab)
	if in.Text != "Apricot" || in.Handle(key(KeyTab)) || in.Handle(key(KeyDown)) {
		t.Errorf("%q", in.Text)
	}
	press1(in.Handle, Ctrl|'u')
	if in.Err == nil {
		t.Error("not checked")
	}
	in.Limit = 6
	if press1(in.Handle, 'a', 'p', KeyTab); in.Text != "apple" {
		t.Errorf("%q", in.Text) // Apricot would be too long
	}
	in = Input{Text: "two words", Mask: -1}
	s.Clear()
	in.Draw(s.View(), true)
	snapshot(t, s, "")
	in.Pos = len(in.Text) // where the words begin must not show
	if press1(in.Handle, Ctrl|KeyLeft); in.Pos != 0 {
		t.Error("at", in.Pos)
	}
	if press1(in.Handle, KeyEnd, Ctrl|'w'); in.Text != "" {
		t.Errorf("%q", in.Text)
	}
}

func TestViewport(t *testing.T) {
	s := NewScreen(12, 3)
	text := "alpha\nbeta is a long line\ngamma\ndelta\nepsilon"
	p := Viewport{Numbers: true}
	show := func(want string) {
		t.Helper()
		s.Clear()
		p.Draw(s.View(), text)
		snapshot(t, s, want)
	}
	show("1 alpha\n2 beta is a\n3 gamma")
	press1(p.Handle, KeyRight)
	show("1\n2 s a long l\n3")
	p.Highlight(regexp.MustCompile("a (long|b)|lta|line|epsilon").FindAllStringIndex(text, -1))
	show("1\n2 s a long l\n3") // the first match is visible already
	p.Next(-1)
	show("3 gamma\n4 delta\n5 epsilon")
	if !p.AtEnd() || p.Percent() != 100 {
		t.Error("not at the end")
	}
	p.Next(1)
	p.Next(1)
	press1(p.Handle, KeyHome)
	p.Wrap = true
	show("1 alpha\n2 beta is a\n  long line")

	p = Viewport{Wrap: true, Style: func(line int) Style { return Style{Bg: Color(line%2) * Red} }}
	s.Resize(6, 2)
	show("alpha\nbeta")
	for i, want := range []Color{0, Red} {
		if got := s.back[i*s.W].Bg; got != want {
			t.Errorf("background of line %d is %x", i, got)
		}
	}
	p.Top = 5 // gamma, which has to stay there
	s.Resize(9, 2)
	if show("gamma\ndelta"); p.Lines() != 6 {
		t.Error("lines", p.Lines())
	}
	s.Resize(12, 3)

	log := Viewport{Follow: true}
	log.Draw(s.View(), "x\ny\nz\n1\n2")
	log.Highlight([][]int{{0, 1}, {2, 3}}) // is more important than following
	log.Next(1)
	log.Draw(s.View(), "x\ny\nz\n1\n2")
	if cur, n := log.Highlighted(); log.Top > 1 || cur != 1 || n != 2 {
		t.Error("highlight is not visible", log.Top, cur, n)
	}

	log = Viewport{Follow: true}
	text = "1\n2\n3\n4"
	log.Draw(s.View(), text)
	text += "\n5"
	s.Clear()
	log.Draw(s.View(), text)
	snapshot(t, s, "3\n4\n5")
	press1(log.Handle, KeyUp)
	text += "\n6"
	s.Clear()
	log.Draw(s.View(), text)
	snapshot(t, s, "2\n3\n4")
}

func TestPicker(t *testing.T) {
	s := NewScreen(20, 5)
	items := []string{"main.go", "Makefile", "go.mod", "domain", "README"}
	p := Picker{Title: "Files", Items: "files"}
	p.Update(len(items), func(i int) string { return items[i] })
	show := func(want string) {
		t.Helper()
		s.Clear()
		p.Draw(s.View(), nil)
		snapshot(t, s, want)
	}
	show("Files\n5 files\nmain.go            ┃\nMakefile           ┃\ngo.mod             │")
	// All of this arrives between two frames.
	press1(p.Handle, '/', 'm', 'a', KeyDown, KeyEnter)
	if p.Index() != 1 {
		t.Error("picked", p.Index())
	}
	show("/ ma\n3 of 5 files\nmain.go\nMakefile\ndomain")
	press1(p.Handle, KeyEsc)
	if p.Index() != 1 || p.Handle(key(KeyEsc)) || p.Handle(key(KeyEnter)) {
		t.Error("filter was not left properly")
	}
	press1(p.Handle, '/', 'z')
	if p.Index() != -1 {
		t.Error("picked", p.Index())
	}
	show("/ z\n0 of 5 files")
	items = items[:2]
	p.Update(len(items), p.text)
	press1(p.Handle, KeyBackspace, 'm')
	show("/ m\n2 of 2 files\nmain.go\nMakefile")
	p.InOrder, p.Match = true, func(_, text string) (int, bool) { return 0, text != "main.go" }
	press1(p.Handle, 'x')
	if p.Index() != 1 {
		t.Error("custom match", p.Index())
	}
	p = Picker{}
	many := func(i int) string { return "item" + strconv.Itoa(i) }
	p.Update(100, many)
	press1(p.Handle, KeyEnd)
	if p.Update(10, many); p.Index() != 9 {
		t.Error("at", p.Index(), "of 10")
	}
	if p.Filter.Text = "7"; p.Index() != 7 {
		t.Error("filter set by the program gives", p.Index())
	}
}

func TestFuzzy(t *testing.T) {
	better := func(pattern, a, b string) {
		t.Helper()
		x, ok1 := Fuzzy(pattern, a)
		y, ok2 := Fuzzy(pattern, b)
		if !ok1 || !ok2 || x <= y {
			t.Errorf("%q: %q has %d %v, %q has %d %v", pattern, a, x, ok1, b, y, ok2)
		}
	}
	better("foo", "Foobar", "a foo")
	better("foo", "a foo", "afoo")
	better("foo", "afoo", "f o o")
	better("fb", "FooBar", "afxb")
	better("é", "É", "xé")
	better("οδος", "ΟΔΟΣ", "ΧΟΔΟΣ")
	if _, ok := Fuzzy("ba", "ab"); ok {
		t.Error("order is ignored")
	}
}

func TestTree(t *testing.T) {
	s := NewScreen(16, 6)
	roots := []*Node{
		{Text: "a", Open: true, Kids: []*Node{{Text: "b", Kids: []*Node{{Text: "c"}, {Text: "d"}}}, {Text: "e"}}},
		{Text: "f"},
	}
	var tr Tree
	show := func(want string) {
		t.Helper()
		s.Clear()
		tr.Draw(s.View(), roots)
		snapshot(t, s, want)
	}
	show("▾ a\n├ ▸ b\n╰   e\n  f")
	press1(tr.Handle, KeyDown, KeyRight, KeyRight, KeyDown) // without drawing in between
	if n := tr.Current(); n.Text != "d" {
		t.Error("at", n.Text)
	}
	show("▾ a\n├ ▾ b\n│ ├   c\n│ ╰   d\n╰   e\n  f")
	click := Event{Kind: EventMouse, Key: MouseLeft, X: 5, Y: 5}
	roots[0].Kids = roots[0].Kids[:1] // f is still shown in the row that was clicked
	if !tr.Handle(click) || tr.Current().Text != "f" {
		t.Error("clicked", tr.Current().Text)
	}
	roots[0].Kids = append(roots[0].Kids, &Node{Text: "e"})
	press1(tr.Handle, KeyUp, KeyUp)
	tr.Row = func(v View, n *Node) { v.PrintRight(0, Style{}, n.Text) }
	show("▾              a\n├ ▾            b\n│ ├            c\n│ ╰            d\n╰              e\n               f")
	tr.Row = nil
	press1(tr.Handle, KeyLeft, KeyLeft, KeyLeft, ' ')
	show("▸ a\n  f")
	roots[0].Open = true
	tr.Draw(s.View(), roots)
	press1(tr.Handle, KeyEnd)
	roots = append([]*Node{{Text: "new"}}, roots...)
	tr.roots = roots
	if press1(tr.Handle, KeyRight); tr.Current().Text != "f" {
		t.Error("cursor slipped to", tr.Current().Text)
	}
	tr.Draw(s.View(), nil)
	if tr.Current() != nil || tr.Handle(key(KeyRight)) {
		t.Error("empty tree")
	}
}

func TestFilePicker(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"b.go", "a.txt", ".hidden", "sub/c.go"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, f), make([]byte, 1234), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := NewScreen(30, 5)
	f := FilePicker{Dir: dir, Ext: []string{".go"}}
	show := func(want string) {
		t.Helper()
		s.Clear()
		f.Draw(s.View())
		_, got, _ := strings.Cut(strings.TrimRight(s.String(), "\n"), "\n")
		if got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	}
	show("sub/\na.txt\nb.go")
	press1(f.Handle, KeyDown, KeyEnter)
	if f.Picked != "" {
		t.Error("picked", f.Picked)
	}
	press1(f.Handle, KeyDown, KeyEnter)
	if f.Picked != filepath.Join(dir, "b.go") {
		t.Error("picked", f.Picked)
	}
	os.WriteFile(filepath.Join(dir, "0"), nil, 0o644)
	if f.Reload(); f.Path() != filepath.Join(dir, "b.go") {
		t.Error("cursor slipped to", f.Path())
	}
	press1(f.Handle, KeyHome, KeyRight)
	show("c.go")
	press1(f.Handle, KeyLeft)
	if f.Dir != dir || f.Path() != filepath.Join(dir, "sub") {
		t.Error("at", f.Dir, f.Path())
	}
	f.Ext = []string{".go", ".TAR.gz"}
	f.Dirs = false
	if !f.allowed("x.tar.GZ") || f.allowed("x.gz") {
		t.Error("extensions")
	}
	f.Dirs = true
	press1(f.Handle, ' ')
	if f.Picked != filepath.Join(dir, "sub") {
		t.Error("picked", f.Picked)
	}
	f.Dir = filepath.Join(dir, "missing")
	f.Draw(s.View())
	if f.Err == nil || f.Path() != "" {
		t.Error("no error")
	}
	if got := byteSize(999) + byteSize(1234) + byteSize(999_600) + byteSize(math.MaxInt64); got != "999 B1.2 kB1.0 MB9.2 EB" {
		t.Error(got)
	}
}

func TestHelpAndPager(t *testing.T) {
	s := NewScreen(26, 2)
	quit := Bind("quit", 'q', Ctrl|'c')
	groups := [][]Binding{{Bind("up", KeyUp), Bind("down", KeyDown)}, {quit, {Help: "no", Keys: []Key{'n'}, Disabled: true}}}
	Help{}.Draw(s.View(), groups...)
	snapshot(t, s, "↑ up • ↓ down …")
	s.Clear()
	Help{Full: true}.Draw(s.View(), groups...)
	snapshot(t, s, "↑ up     q/ctrl+c quit\n↓ down")
	if !quit.Is(key('q')) || quit.Is(key('n')) || groups[1][1].Is(key('n')) || quit.Is(Event{Kind: EventTick}) {
		t.Error("Is")
	}

	p := Pager{PerPage: 4}
	if from, to := p.Bounds(10); from != 0 || to != 4 {
		t.Error(from, to)
	}
	press1(p.Handle, KeyRight, KeyRight, KeyRight)
	if from, to := p.Bounds(10); from != 8 || to != 10 {
		t.Error(from, to)
	}
	s.Clear()
	p.Draw(s.View())
	p.Draw(s.View().Sub(0, 1, 2, 1))
	snapshot(t, s, "○○●\n3/")
	if from, to := p.Bounds(0); from != 0 || to != 0 || p.Pages() != 1 {
		t.Error(from, to)
	}
}

func TestTimeWidgets(t *testing.T) {
	tm := Timer{Timeout: 30 * time.Millisecond}
	if tm.Left() != tm.Timeout || tm.Done() {
		t.Error("runs before it is started")
	}
	tm.Start()
	time.Sleep(10 * time.Millisecond)
	tm.Toggle()
	left := tm.Left()
	if left > 20*time.Millisecond || tm.Left() != left {
		t.Error("does not stop", left)
	}
	tm.Toggle()
	time.Sleep(left)
	if !tm.Done() {
		t.Error("not done")
	}
	tm.Reset()
	if !tm.Running() || tm.Done() {
		t.Error("reset")
	}

	now := time.Unix(1000, 0)
	if SpinLine.Frame(now) == SpinLine.Frame(now.Add(SpinLine.Every)) || (Spinner{}).Frame(now) != "" {
		t.Error("spinner")
	}
	SpinDot.Frame(time.Time{})

	s := NewScreen(10, 1)
	p := Progress{From: RGB(0), To: RGB(0xff8000)}
	p.Draw(s.View(), 0.5)
	snapshot(t, s, "██▌    50%")
	if got, want := Blend(RGB(0), RGB(0xff8000), 0.5), RGB(0x804000); got != want {
		t.Errorf("%x", got)
	}
	for i := 0; i < 20; i++ {
		before := p.shown
		p.step(1, 100*time.Millisecond)
		if p.shown < before || p.shown > 1 {
			t.Fatal("not monotonic")
		}
	}
	if p.shown != 1 {
		t.Error("never arrives", p.shown)
	}
}

func TestVi(t *testing.T) {
	if Vi(key('j')).Key != KeyDown || Vi(key('x')).Key != 'x' {
		t.Error("Vi")
	}
}

// TestShrink changes the data of widgets between frames.
func TestShrink(t *testing.T) {
	s := NewScreen(10, 3)
	ta := TextArea{Text: "one\ntwo"}
	ta.Select(0, 7)
	ta.Text = "o"
	if line, col := ta.Cursor(); ta.Selected() != "" || line != 0 || col != 1 {
		t.Error(ta.Selected(), line, col)
	}
	ta.Draw(s.View(), true)
	if ta.Handle(Event{Kind: EventMouse, Key: MouseDrag, X: 0}) || ta.Handle(Event{Kind: EventMouse, Key: MouseRelease}) {
		t.Error("a drag that began elsewhere was handled")
	}
	ta.Select(0, 0)
	if press1(ta.Handle, KeyRight); ta.Pos != 1 {
		t.Error("an empty selection swallows Right")
	}
	ta.Text, ta.Pos = "a\tb\r\nc", 2
	if _, col := ta.Cursor(); col != 1+tabWidth {
		t.Error("column after a tab is", col)
	}
	s.Clear()
	ta.Draw(s.View(), true)
	snapshot(t, s, "a    b\nc")
}

func TestLineBreaks(t *testing.T) {
	ta := TextArea{Text: "one\r\ntwo"}
	if press1(ta.Handle, KeyEnd, '!', KeyRight, 'x', KeyLeft, KeyBackspace, 'y'); ta.Text != "one!yxtwo" {
		t.Errorf("%q", ta.Text)
	}
	in := Input{}
	in.Handle(Event{Kind: EventPaste, Text: "a\r\nb\rc\nd"})
	if in.Text != "a b c d" {
		t.Errorf("%q", in.Text)
	}
	if line, rest := Wrap(" abcdef", 6); line != "" || rest != "abcdef" {
		t.Errorf("%q %q", line, rest)
	}
	in = Input{Limit: 3}
	in.Handle(Event{Kind: EventPaste, Text: "🇩🇪🇫🇷"})
	if in.Text != "🇩🇪" {
		t.Errorf("%q", in.Text)
	}
	in.Check = func(string) error { return errors.New("no") }
	if in.Set("🇩🇪"); in.Err == nil || in.Pos != len("🇩🇪") {
		t.Error("not checked", in.Err, in.Pos)
	}
}

func TestLines(t *testing.T) {
	ta := TextArea{Text: "some words that do not fit\nx"}
	s := NewScreen(12, 9)
	for _, ta.Numbers = range []bool{false, true} {
		n := ta.Lines(12)
		s.Clear()
		ta.Draw(s.View(), false)
		if got := strings.Count(strings.TrimRight(s.String(), "\n"), "\n") + 1; got != n {
			t.Errorf("Lines says %d:\n%s", n, s)
		}
	}
	ta = TextArea{Text: "one two\nthree"}
	if press1(ta.Handle, KeyDown); ta.Pos != len("one two\n") {
		t.Error("Down before the first frame goes to", ta.Pos)
	}
}

// TestLog is about a text that keeps growing.
func TestLog(t *testing.T) {
	s := NewScreen(9, 3)
	log := Viewport{Follow: true}
	text := "0"
	add := func(n int) {
		for i := 0; i < n; i++ {
			text += "\n" + strconv.Itoa(i)
		}
	}
	add(9)
	log.Draw(s.View(), text)
	log.Highlight(nil)
	add(1)
	log.Draw(s.View(), text)
	if !log.AtEnd() {
		t.Error("clearing the highlights stops following")
	}
	add(5)
	log.Draw(s.View().Sub(0, 0, 9, 0), text) // no room at all
	if log.Percent() != 100 {
		t.Error("percent", log.Percent())
	}
	log.Draw(s.View(), text)
	if !log.AtEnd() {
		t.Error("having no room stops following")
	}
	log.Highlight([][]int{{0, 1}, {4, 5}, {20, 21}})
	log.Next(1)
	log.Draw(s.View(), text)
	top := log.Top
	add(1)
	log.UpdateHighlight([][]int{{0, 1}, {4, 5}, {20, 21}, {len(text) - 1, len(text)}})
	log.Draw(s.View(), text)
	if at, n := log.Highlighted(); at != 1 || n != 4 || log.Top != top {
		t.Error("at highlight", at, "of", n, "line", log.Top)
	}
	log.UpdateHighlight(nil)
	if at, _ := log.Highlighted(); at != 0 {
		t.Error("at highlight", at)
	}

	// A narrower text that begins with the same line.
	p := Viewport{}
	p.Draw(s.View(), "x\n"+strings.Repeat("long ", 9))
	press1(p.Handle, KeyRight, KeyRight, KeyRight)
	s.Clear()
	p.Draw(s.View(), "x\ny")
	snapshot(t, s, "x\ny")
}

func TestSpans(t *testing.T) {
	s := NewScreen(6, 4)
	p := Viewport{Wrap: true, Spans: func(line int) []Span {
		return [][]Span{{{0, 2, Style{Fg: Red}}, {3, 8, Style{Fg: Blue}}}, {{-5, 1, Style{Fg: Green}}, {2, 99, Style{Fg: Red}}}}[line]
	}}
	p.Highlight([][]int{{1, 5}})
	p.Mark.Bg = White
	p.Draw(s.View(), "ab cdefgh\nx👩‍💻y")
	snapshot(t, s, "ab\ncdefgh\nx👩‍💻y")
	got := ""
	for i := range s.back {
		c := s.back[i]
		if i%s.W == 0 {
			got += "|"
		}
		switch {
		case c.Bg != 0:
			got += "m"
		case c.r == 0:
			got += " "
		default:
			got += map[Color]string{0: ".", Red: "r", Blue: "b", Green: "g"}[c.Fg]
		}
	}
	if got != "|rm    |mmbbb.|grrr  |      " {
		t.Error(got)
	}
	if s.back[2*s.W+1].r < clusterLo {
		t.Error("the emoji was split")
	}
}

func TestPrintFit(t *testing.T) {
	s := NewScreen(5, 5)
	for y, text := range []string{"hello", "hello!", "世界!", "世界人", ""} {
		s.View().PrintFit(0, y, Style{}, text)
	}
	snapshot(t, s, "hello\nhell…\n世界!\n世界…")
	s = NewScreen(3, 1)
	s.View().Spark(Style{}, []float64{1, math.NaN(), 2}, 0)
	if got := s.String(); !strings.Contains(got, "█") {
		t.Errorf("NaN spoils the scale: %q", got)
	}
}

// TestIncrementalLayout compares it with starting over.
func TestIncrementalLayout(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	parts := []string{"a", " ", "\n", "word ", "\r\n", "世界", "\t", "e\u0301", "\u0301", "a long line that has to be wrapped", "\n\n", "\xff"}
	for i := 0; i < 3000; i++ {
		var l lines
		text, width := "", r.Intn(12)
		for k := 0; k < 12; k++ {
			i := r.Intn(len(text) + 1)
			j := i + r.Intn(len(text)-i+1)
			switch add := parts[r.Intn(len(parts))]; r.Intn(4) {
			case 0:
				text = text[:i] + add + text[j:]
			case 1:
				text = text[:i] + add + text[i:]
			default:
				text += add
			}
			l.layout(text, width)
			var want lines
			want.layout(text, width)
			if !slices.Equal(l.at, want.at) || l.n != want.n || l.widest < want.widest {
				t.Fatalf("%q at %d:\n%v\n%v", text, width, l, want)
			}
		}
	}
}

func TestCursorShape(t *testing.T) {
	s := NewScreen(3, 1)
	s.Render(nil)
	s.Cursor = CursorBar
	s.View().Cursor(0, 0)
	if got := string(s.Render(nil)); got != "\x1b[6 q\x1b[?25h" {
		t.Errorf("%q", got)
	}
	if got := s.Render(nil); len(got) != 0 {
		t.Errorf("%q", got)
	}
}
