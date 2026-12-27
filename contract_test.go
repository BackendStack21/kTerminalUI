package ktui

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// The fuzz targets in this file check what the documentation promises, taking
// it literally. Where a promise can be restated as a naive implementation, that
// is what the result is compared with.

// FuzzViewContract is about layout and drawing.
func FuzzViewContract(f *testing.F) {
	for i := 0; i < 20; i++ {
		f.Add([]byte{30, 8, byte(i), 5, 9, 12, 14, 3, byte(i), 1, 2, 3, 4, 5, 6, 7, 8, 9})
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		tp := &tape{data}
		w, h := tp.byte()%40, tp.byte()%12
		s := NewScreen(w, h)
		for i := range s.back {
			s.back[i] = cell{'#', Style{Fg: Red}}
		}
		v := s.View().Sub(tp.num(), tp.num(), tp.num(), tp.num())
		if tp.byte() < 40 {
			v = View{} // on which drawing does nothing
		}
		inside := func(i int) bool {
			x, y := i%w-v.x, i/w-v.y
			return x >= 0 && y >= 0 && x < v.W && y < v.H
		}
		defer func() { // everything drawn through it is clipped to it
			if t.Failed() {
				return
			}
			for i, c := range s.back {
				if !inside(i) && c != (cell{'#', Style{Fg: Red}}) {
					t.Fatalf("cell %d is outside of %+v but became %+v", i, v, c)
				}
			}
			checkBuffer(t, s)
		}()
		st, str := tp.style(), tp.str()
		tiles := func(vertical bool, parts ...View) { // together fill v
			at := 0
			for _, p := range parts {
				size, x, y, across := p.H, v.x, v.y+at, p.W == v.W
				if !vertical {
					size, x, y, across = p.W, v.x+at, v.y, p.H == v.H
				}
				if !across || size > 0 && (p.x != x || p.y != y) {
					t.Fatalf("%+v at %d of %+v", p, at, v)
				}
				at += size
			}
			if vertical && at != v.H || !vertical && at != v.W {
				t.Fatalf("parts add up to %d of %+v", at, v)
			}
		}
		switch op := tp.byte() % 17; op {
		case 0, 1, 2, 3:
			rest, n := v, tp.num()
			cut := [...]func(int) View{rest.CutTop, rest.CutBottom, rest.CutLeft, rest.CutRight}[op](n)
			parts := []View{cut, rest}
			if op%2 == 1 {
				parts = []View{rest, cut}
			}
			tiles(op < 2, parts...)
			if size := [...]int{cut.H, cut.H, cut.W, cut.W}[op]; size != min(max(n, 0), []int{v.H, v.W}[op/2]) {
				t.Fatalf("cut %d off %+v: %+v", n, v, cut)
			}
		case 4, 5:
			n := 1 + tp.byte()%20
			var parts []View
			lo, hi := w+h, 0
			for i := 0; i < n; i++ {
				p, size := v.Row(i, n), 0
				if size = p.H; op == 5 {
					p = v.Col(i, n)
					size = p.W
				}
				parts, lo, hi = append(parts, p), min(lo, size), max(hi, size)
			}
			if tiles(op == 4, parts...); hi-lo > 1 {
				t.Fatalf("%d parts of %+v have sizes from %d to %d", n, v, lo, hi)
			}
		case 6:
			cw, ch := max(tp.num(), 0), max(tp.num(), 0)
			c := v.Center(cw, ch)
			if c.W != min(cw, v.W) || c.H != min(ch, v.H) {
				t.Fatalf("Center(%d, %d) of %+v is %+v", cw, ch, v, c)
			}
			if l, r := c.x-v.x, v.x+v.W-c.x-c.W; c.W > 0 && c.H > 0 && (l-r > 1 || r-l > 1) {
				t.Fatalf("%+v is not in the middle of %+v", c, v)
			}
		case 7:
			for x := 0; x < v.W; x++ {
				if y := tp.num(); y >= 0 && y < v.H {
					v.Cursor(x, y)
					ex, ey, ok := v.Hit(Event{Kind: EventMouse, X: s.curX, Y: s.curY})
					if !ok || ex != x || ey != y {
						t.Fatalf("hit %d,%d %v, want %d,%d", ex, ey, ok, x, y)
					}
				}
			}
		case 8: // Print
			x, y := tp.num(), tp.num()
			end := v.Print(x, y, st, str)
			if y >= 0 && y < v.H && v.W > 0 && x < v.W && x > -1<<20 {
				if want := x + Width(str); want <= v.W && end != want || want > v.W && end < v.W {
					t.Fatalf("Print(%d, %q) of width %d returns %d in %+v", x, str, Width(str), end, v)
				}
			}
		case 9: // PrintFit
			y := tp.byte() % 8
			v.PrintFit(0, y, st, str)
			if y < v.H && v.W > 0 {
				last := s.back[(v.y+y)*w+v.x+v.W-1].r
				if cut := Width(str) > v.W; cut && last != '…' || !cut && last == '…' && !strings.Contains(str, "…") {
					t.Fatalf("%q in %d columns ends in %q", str, v.W, last)
				}
			}
		case 10: // Text
			skip := tp.num()
			var want []string
			for line, rest := Wrap(str, v.W); ; line, rest = Wrap(rest, v.W) {
				if want = append(want, line); rest == "" {
					break
				}
			}
			if n := v.Text(st, str, skip); n != len(want) {
				t.Fatalf("%q has %d lines of %d columns, not %d", str, len(want), v.W, n)
			}
			ref := NewScreen(w, h)
			copy(ref.back, s.back)
			rv := v
			if rv.s != nil {
				rv.s = ref
			}
			for y := 0; y < v.H; y++ {
				if skip >= 0 && y < len(want)-skip {
					rv.Print(0, y, st, want[y+skip])
				}
			}
			if skip >= 0 && !slices.Equal(ref.back, s.back) && len(ref.clusters) == 0 {
				t.Fatalf("Text(%q, %d):\n%s\nwant:\n%s", str, skip, s, ref)
			}
		case 11: // Paint: what a style leaves unset is taken from it
			p := v.Paint(st)
			over := tp.style()
			p.Set(0, 0, over, 'x')
			if v.W > 0 && v.H > 0 {
				want := Style{over.Fg, over.Bg, over.Attr | st.Attr}
				if want.Fg == 0 {
					want.Fg = st.Fg
				}
				if want.Bg == 0 {
					want.Bg = st.Bg
				}
				if got := s.back[v.y*w+v.x]; got != (cell{'x', want}) {
					t.Fatalf("got %+v, want style %+v", got, want)
				}
			}
		case 12:
			var b Border
			for i := range b {
				b[i] = rune(tp.byte()<<9 | tp.byte())
			}
			in := v.Box(b, st, str)
			if v.W >= 2 && v.H >= 2 && (in.W != v.W-2 || in.H != v.H-2 || in.W > 0 && in.H > 0 && (in.x != v.x+1 || in.y != v.y+1)) {
				t.Fatalf("inside of %+v is %+v", v, in)
			}
			for y := 0; y < in.H; y++ {
				for x := 0; x < in.W; x++ {
					if s.back[(in.y+y)*w+in.x+x].r != '#' {
						t.Fatal("Box draws on the inside")
					}
				}
			}
		case 13:
			v.Scrollbar(tp.num(), tp.num(), tp.num())
			v.Gauge(st, float64(tp.num())/16)
		case 14:
			v.PrintRight(tp.byte()%8, st, str)
			v.PrintCenter(tp.byte()%8, st, str)
			x, y, pattern := tp.num(), tp.byte()%8, tp.str()
			end := v.PrintMatch(x, y, st, st, str, pattern)
			a, b := v, v // it is like Print
			a.s, b.s = NewScreen(w, h), NewScreen(w, h)
			a.PrintMatch(x, y, st, st, str, pattern)
			if want := b.Print(x, y, st, str); end != want || a.s.String() != b.s.String() {
				t.Fatalf("%q ends at %d as\n%s, not at %d as\n%s", str, end, a.s, want, b.s)
			}
		case 15: // widgets on any view
			(&Table{Cols: []Column{{str, 3, true}, {str, 0, false}}}).Draw(v, 5, func(v View, _, _ int) { v.Print(0, 0, st, str) })
			(&Input{Text: str, Style: st}).Draw(v, true)
			Help{}.Draw(v, []Binding{Bind(str, 'x')})
			(&Pager{total: tp.num()}).Draw(v)
		default:
			(&TextArea{Text: str, Numbers: true}).Draw(v, true)
			(&Viewport{Numbers: true, Wrap: true}).Draw(v, str)
			(&Progress{From: Red, To: Blue}).Draw(v, float64(tp.num())/99)
			v.Spark(st, []float64{1, 2, 3}, 0)
		}
	})
}

// clone copies what a widget consists of, but not what it refers to.
func clone(widget any) any {
	c := reflect.New(reflect.TypeOf(widget).Elem())
	c.Elem().Set(reflect.ValueOf(widget).Elem())
	return c.Interface()
}

// FuzzWidgetContract is about how widgets react to events.
func FuzzWidgetContract(f *testing.F) {
	for i := 0; i < 40; i++ {
		f.Add([]byte{20, 6, byte(i), byte(i * 7), 90, 200, byte(i), 3, 170, byte(i * 3), 100, 1, 3, 5, 99, 101, 47, 190, 97, 190, 98})
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		tp := &tape{data}
		s := NewScreen(1+tp.byte()%30, 1+tp.byte()%8)
		words := []string{"alpha", "Alpine", "beta", "a b", "x", "", "gamma ray", "ALP", "世界", "albatross"}
		words = words[:tp.byte()%len(words)]
		str := func() string { return strings.ToValidUTF8(tp.str(), "?") }
		event := func() Event {
			ev := tp.event()
			ev.Text = strings.ToValidUTF8(ev.Text, "?")
			return ev
		}
		n := 0
		handle := func(widget any, h func(Event) bool, ev Event) bool {
			before := clone(widget)
			used := h(ev)
			// Handle methods report whether they used the event.
			if !used && !reflect.DeepEqual(strip(before), strip(clone(widget))) {
				t.Fatalf("%T did not use %v but changed from\n%+v to\n%+v", widget, ev, before, clone(widget))
			}
			n++
			return used
		}
		steps := func(f func()) {
			for n < 60 && len(tp.b) > 0 {
				f()
			}
		}
		v := s.View()
		draw := func() bool { s.Clear(); return tp.byte()&3 != 0 }

		switch tp.byte() % 9 {
		case 0:
			var l List
			l.Height = tp.byte() % 3
			steps(func() {
				count := tp.byte() % 40
				var rows []int
				s.Clear()
				l.Draw(v, count, func(r View, i int) { rows = append(rows, i) })
				_, fit := l.rows(v.H)
				if len(rows) != min(fit, count) || count > 0 && !slices.Contains(rows, l.Cursor) {
					t.Fatalf("rows %v of %d, cursor %d", rows, count, l.Cursor)
				}
				if bar := strings.Contains(s.String(), "┃"); bar != (count > fit && v.W > 1) {
					t.Fatalf("scrollbar is %v with %d rows in %d", bar, count, fit)
				}
				was, ev := l.Cursor, event()
				used := handle(&l, l.Handle, ev)
				if l.Cursor < 0 || l.Cursor >= max(count, 1) {
					t.Fatalf("cursor at %d of %d", l.Cursor, count)
				}
				if ev.Key == KeyDown && (!used || l.Cursor != max(min(was+1, count-1), 0)) || ev.Key == KeyHome && l.Cursor != 0 {
					t.Fatalf("%v moved from %d to %d", ev.Key, was, l.Cursor)
				}
			})
		case 1:
			in := Input{Text: str(), Limit: tp.byte() % 9, Suggest: words}
			bad := errors.New("too short")
			in.Check = func(s string) error {
				if len(s) < 3 {
					return bad
				}
				return nil
			}
			in.Pos = len(in.Text)
			start := utf8.RuneCountInString(in.Text)
			steps(func() {
				if draw() {
					in.Draw(v, true)
				}
				was, offer, ev := in, in.Suggestion(), event()
				used := handle(&in, in.Handle, ev)
				if offer != "" && !(slices.Contains(words, offer) && len(offer) > len(was.Text) && strings.EqualFold(offer[:len(was.Text)], was.Text)) {
					t.Fatalf("%q was suggested for %q", offer, was.Text)
				}
				switch ev.Key {
				case KeyEnter, KeyEsc:
					if used {
						t.Fatal("used", ev.Key)
					}
				case KeyTab, KeyUp, KeyDown:
					if used != (offer != "") {
						t.Fatalf("used %v: %v, with suggestion %q", ev.Key, used, offer)
					}
				}
				if in.Text != was.Text && in.Err != in.Check(in.Text) {
					t.Fatalf("Err is %v for %q", in.Err, in.Text)
				}
				start = checkEditor(t, in.Text, in.Pos, in.Limit, start)
				if strings.ContainsAny(in.Text, "\n") && !strings.Contains(was.Text, "\n") {
					t.Fatalf("line break in %q", in.Text)
				}
			})
		case 2:
			ta := TextArea{Text: str(), Limit: tp.byte() % 9, Numbers: tp.byte()&1 == 0}
			start := utf8.RuneCountInString(ta.Text)
			steps(func() {
				if draw() {
					ta.Draw(v, true)
				}
				if tp.byte() < 20 {
					a, b := tp.num(), tp.num()
					ta.Select(a, b)
					a, b = floor(ta.Text, a), floor(ta.Text, b)
					if from, to := ta.Selection(); from != min(a, b) || to != max(a, b) || ta.Pos != b {
						t.Fatalf("selected %d to %d, not %d to %d", from, to, a, b)
					}
				}
				ev := event()
				if used := handle(&ta, ta.Handle, ev); used && (ev.Key == KeyEsc || ev.Key == KeyTab) {
					t.Fatal("used", ev.Key)
				}
				from, to := ta.Selection()
				if ta.Selected() != ta.Text[from:to] || from > to || ta.Pos != from && ta.Pos != to {
					t.Fatalf("selection from %d to %d, cursor at %d", from, to, ta.Pos)
				}
				line, col := ta.Cursor()
				lines := strings.Split(ta.Text[:ta.Pos], "\n")
				if line != len(lines)-1 || col != Width(lines[line]) {
					t.Fatalf("cursor at %d,%d in %q", line, col, ta.Text[:ta.Pos])
				}
				start = checkEditor(t, ta.Text, -1, ta.Limit, start)
			})
		case 3:
			p := Picker{InOrder: tp.byte()&1 == 0}
			p.Update(len(words), func(i int) string { return words[i] })
			steps(func() {
				if draw() {
					p.Draw(v, nil)
				}
				if tp.byte() < 20 {
					words = append(words[:len(words):len(words)], str())
					p.Update(len(words), func(i int) string { return words[i] })
				}
				typing, was, ev := p.Typing, p.Index(), event()
				used := handle(&p, p.Handle, ev)
				if ev.Key == KeyEnter && used != typing {
					t.Fatalf("Enter used: %v, typing: %v", used, typing)
				}
				if ev.Key == KeyEsc && (p.Typing || p.Filter.Text != "" || was >= 0 && p.Index() != was) {
					t.Fatalf("after Esc filter is %q, item %d, was %d", p.Filter.Text, p.Index(), was)
				}
				// The naive way to filter.
				var want []int
				for i, w := range words {
					if _, ok := Fuzzy(p.Filter.Text, w); ok {
						want = append(want, i)
					}
				}
				if !p.InOrder {
					slices.SortStableFunc(want, func(a, b int) int {
						x, _ := Fuzzy(p.Filter.Text, words[a])
						y, _ := Fuzzy(p.Filter.Text, words[b])
						return y - x
					})
				}
				var got []int
				p.List.Height = 0
				tall := NewScreen(20, 80)
				p.Draw(tall.View(), func(_ View, i int) { got = append(got, i) })
				if len(want) < 70 && !slices.Equal(got, want) {
					t.Fatalf("%q in %q: got %v, want %v", p.Filter.Text, words, got, want)
				}
				if i := p.Index(); i != -1 && !slices.Contains(want, i) || i == -1 && len(want) > 0 {
					t.Fatalf("at item %d of %v", i, want)
				}
			})
		case 4:
			text := str()
			p := Viewport{Wrap: tp.byte()&1 == 0, Follow: tp.byte()&1 == 0, Numbers: tp.byte()&1 == 0}
			p.Spans = func(int) []Span {
				from := tp.num() / 2
				return []Span{{from, from + tp.byte()%9, Style{Fg: Red}}, {from + 9, tp.num(), Style{Fg: Blue}}}
			}
			steps(func() {
				atEnd := p.AtEnd()
				if tp.byte()&1 == 0 {
					text += "\n" + str()
				}
				s.Clear()
				if tp.byte() < 30 {
					p.Draw(v.Sub(0, 0, v.W, 0), text)
				}
				p.Draw(v, text)
				if p.Follow && atEnd && !p.AtEnd() {
					t.Fatal("does not follow")
				}
				if c := p.Percent(); c < 0 || c > 100 || p.AtEnd() != (c == 100) {
					t.Fatalf("%d%%, at end: %v", c, p.AtEnd())
				}
				if want := strings.Count(text, "\n") + 1; !p.Wrap && p.Lines() != want {
					t.Fatalf("%d lines, not %d", p.Lines(), want)
				}
				if tp.byte() < 40 && text != "" {
					at := tp.byte() % len(text)
					p.Highlight([][]int{{at, at + 1}})
					p.Draw(v, text)
					if l := p.lines.find(at); l < p.Top || l >= p.Top+v.H {
						t.Fatalf("highlight in line %d, showing from %d", l, p.Top)
					}
				}
				ev := event()
				handle(&p, p.Handle, ev)
				if ev.Key == KeyEnd && !p.AtEnd() || ev.Key == KeyHome && p.Top != 0 {
					t.Fatalf("%v goes to %d of %d", ev.Key, p.Top, p.Lines())
				}
			})
		case 5:
			nodes := []*Node{{Text: "0", Open: true}}
			for i := 1; i < 12; i++ {
				n := &Node{Text: string(rune('0' + i)), Open: tp.byte()&1 == 0}
				p := nodes[tp.byte()%len(nodes)]
				p.Kids, nodes = append(p.Kids, n), append(nodes, n)
			}
			var visible func(n []*Node) []*Node
			visible = func(nodes []*Node) (all []*Node) {
				for _, n := range nodes {
					if all = append(all, n); n.Open {
						all = append(all, visible(n.Kids)...)
					}
				}
				return all
			}
			tall := NewScreen(30, 20)
			var tr Tree
			var shown []*Node
			tr.Row = func(_ View, n *Node) { shown = append(shown, n) }
			steps(func() {
				shown = nil
				tr.Draw(tall.View(), nodes[:1])
				if want := visible(nodes[:1]); !slices.Equal(shown, want) {
					t.Fatalf("shows %d nodes, not %d", len(shown), len(want))
				}
				was, ev := tr.Current(), event()
				if ev.Kind == EventMouse {
					ev.Y %= 20
				}
				open := was.Open
				used := handle(&tr, tr.Handle, ev)
				now := tr.Current()
				if !slices.Contains(visible(nodes[:1]), now) {
					t.Fatal("cursor is on a hidden node")
				}
				if ev.Key == KeyEnter && used || ev.Key == ' ' && len(was.Kids) > 0 && was.Open == open {
					t.Fatalf("%v: used %v, open %v", ev.Key, used, was.Open)
				}
				if ev.Key == MouseLeft && used && (now != shown[ev.Y] || now == was && len(was.Kids) > 0 && was.Open == open) {
					t.Fatalf("clicked on %s, now at %s", shown[ev.Y].Text, now.Text)
				}
			})
		case 6:
			p := Pager{PerPage: tp.num(), Page: tp.num()}
			steps(func() {
				count := tp.num()
				from, to := p.Bounds(count)
				if from < 0 || to < from || to > max(count, 0) || p.Page < 0 || p.Page >= p.Pages() {
					t.Fatalf("page %d is %d to %d of %d", p.Page, from, to, count)
				}
				if p.Pages() < 50 && count > 0 { // the pages make up the whole
					q, at := p, 0
					for q.Page = 0; ; q.Page++ {
						from, to := q.Bounds(count)
						if from != at {
							t.Fatalf("page %d begins at %d, not %d", q.Page, from, at)
						}
						if at = to; q.Page == q.Pages()-1 {
							break
						}
					}
					if at != count {
						t.Fatalf("pages end at %d of %d", at, count)
					}
				}
				p.Draw(v)
				handle(&p, p.Handle, event())
			})
		case 7:
			text := ""
			m := Markdown{Viewport: Viewport{Follow: tp.byte()&1 == 0}}
			steps(func() {
				atEnd := m.AtEnd()
				if n := tp.byte(); n < 200 {
					text += markdownBombs[n%len(markdownBombs)] + str()
				} else {
					text = text[:floor(text, len(text)/2)]
				}
				v := v.Sub(0, 0, v.W-tp.byte()%3, v.H)
				s.Clear()
				m.Draw(v, text)
				if m.Follow && atEnd && !m.AtEnd() {
					t.Fatalf("does not follow %q", text)
				}
				if n := m.Lines(); m.Top < 0 || m.Top > max(n-v.H, 0) {
					t.Fatalf("line %d of %d", m.Top, n)
				}
				var fresh Markdown // it does not matter what was shown before
				if fresh.Draw(NewScreen(v.W, v.H).View(), text); fresh.Shown() != m.Shown() || !slices.Equal(fresh.spans, m.spans) {
					t.Fatalf("%q is\n%q, but at first\n%q", text, m.Shown(), fresh.Shown())
				}
				if shown := m.Shown(); tp.byte() < 40 && shown != "" && v.H > 0 {
					at := floor(shown, tp.byte()%len(shown))
					m.Highlight([][]int{{at, at + 1}})
					m.Draw(v, text)
					if l := m.lines.find(at); l < m.Top || l >= m.Top+v.H {
						t.Fatalf("highlight in line %d, showing from %d", l, m.Top)
					}
				}
				ev := event()
				handle(&m, m.Handle, ev)
				if ev.Key == KeyEnd && !m.AtEnd() || ev.Key == KeyHome && m.Top != 0 {
					t.Fatalf("%v goes to %d of %d", ev.Key, m.Top, m.Lines())
				}
			})
		default:
			b := Bind(str(), tp.event().Key, tp.event().Key)
			ev := tp.event()
			if want := ev.Key != 0 && slices.Contains(b.Keys, ev.Key); b.Is(ev) != want {
				t.Fatalf("%v triggers %v: %v", ev, b, !want)
			}
			if got := Vi(ev); got.Kind != ev.Kind || got.X != ev.X || got.Text != ev.Text {
				t.Fatal("Vi changed more than the key")
			}
			if b.Disabled = true; b.Is(ev) {
				t.Fatal("disabled binding is triggered")
			}
			Help{}.Draw(v, []Binding{b})
			if strings.TrimSpace(s.String()) != "" {
				t.Fatal("disabled binding is shown")
			}
		}
	})
}

// floor returns the start of the character that pos is in. CR LF is one.
func floor(s string, pos int) int {
	at := 0
	for i := range s {
		if i <= pos {
			at = i
		}
	}
	if pos >= len(s) {
		return len(s)
	}
	if at > 0 && s[at] == '\n' && s[at-1] == '\r' {
		at--
	}
	return at
}

// strip leaves out caches and functions, for reflect.DeepEqual.
func strip(widget any) any {
	switch w := widget.(type) {
	case *Input:
		return []any{w.Text, w.Pos, w.Err, w.Suggestion()}
	case *TextArea:
		c := *w
		from, to := c.Selection()
		return []any{w.Text, w.Pos, from, to}
	case *Picker:
		return []any{w.List, w.Filter.Text, w.Filter.Pos, w.Typing, w.Index()}
	case *Viewport:
		return []any{w.Top, w.Left, w.mark}
	case *Markdown:
		return strip(&w.Viewport)
	case *Tree:
		return []any{w.Current()}
	}
	return widget
}

// checkEditor verifies what is true of all editors of valid text, and returns the
// number of characters, which was before.
func checkEditor(t *testing.T, text string, pos, limit, before int) int {
	t.Helper()
	n := utf8.RuneCountInString(text)
	if limit > 0 && n > max(limit, before) {
		t.Fatalf("%d characters in %q, the limit is %d", n, text, limit)
	}
	if !utf8.ValidString(text) {
		t.Fatalf("invalid %q", text)
	}
	if pos >= 0 && pos != floor(text, pos) {
		t.Fatalf("cursor at %d inside of a character of %q", pos, text)
	}
	return n
}

// FuzzTextContract is about functions of strings.
func FuzzTextContract(f *testing.F) {
	f.Add("fb", "foo bar", 7)
	f.Add("é", "Éa\t☰", 3)
	f.Fuzz(func(t *testing.T, a, b string, w int) {
		// The characters of a appear in b in that order, ignoring case.
		rest, want := b, true
		for _, r := range a {
			i := strings.IndexFunc(rest, func(c rune) bool { return fold(c) == fold(r) })
			if want = want && i >= 0; !want {
				break
			}
			_, n := utf8.DecodeRuneInString(rest[i:])
			rest = rest[i+n:]
		}
		if _, ok := Fuzzy(a, b); ok != want {
			t.Fatalf("Fuzzy(%q, %q) is %v", a, b, ok)
		}
		// Best at the beginning, then at the beginning of a word, then anywhere.
		plain := strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) && fold(r) != 'z' && r < 0x250 {
				return unicode.ToLower(r)
			}
			return -1
		}, a)
		if n := utf8.RuneCountInString(plain); n > 0 && n < 20 {
			first, _ := Fuzzy(plain, plain+"z z")
			word, _ := Fuzzy(plain, "z "+plain+"z")
			inside, _ := Fuzzy(plain, "zz"+plain+" ")
			if first <= word || word <= inside {
				t.Fatalf("%q scores %d, %d, %d", plain, first, word, inside)
			}
		}

		sum := 0
		for s := b; s != ""; {
			r, n, w := next(s)
			if n <= 0 || w < 0 || w > 2 && s[0] != '\t' || n > maxCluster && r == clusterLo {
				t.Fatalf("%q: %d bytes, %d columns", s, n, w)
			}
			s, sum = s[n:], sum+w
		}
		if Width(b) != sum {
			t.Fatalf("width of %q is %d, not %d", b, Width(b), sum)
		}
		for _, r := range b {
			if w := RuneWidth(r); w < 0 || w > 2 {
				t.Fatalf("width of %q is %d", r, w)
			}
		}
		if w = w & 63; w >= 4 { // enough for any character
			for line, rest := Wrap(b, w); ; line, rest = Wrap(rest, w) {
				if Width(line) > w || strings.Contains(line, "\n") {
					t.Fatalf("line %q of %q in %d columns", line, b, w)
				}
				if rest == "" {
					break
				}
			}
		}
	})
}

// FuzzKeyContract is about what programs may rely on in events.
func FuzzKeyContract(f *testing.F) {
	for _, tc := range inputs {
		f.Add([]byte(tc.in))
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		d := &decoder{}
		d.feed(in)
		for final := false; ; {
			ev, ok := d.next(final)
			if !ok {
				if final {
					break
				}
				final = true
				continue
			}
			k, c := ev.Key, ev.Key&^mods
			switch ev.Kind {
			case EventPaste:
				if k != 0 || strings.Contains(ev.Text, "\r") {
					t.Fatalf("paste: %+v", ev)
				}
				continue
			case EventMouse:
				if c < MouseLeft || c > WheelRight || ev.X < 0 || ev.Y < 0 {
					t.Fatalf("mouse: %+v", ev)
				}
			case EventKey:
				if c < ' ' || c >= 0x7f && c < 0xa0 || c > KeyF12 || c < KeyEsc && !utf8.ValidRune(rune(c)) {
					t.Fatalf("key %#x", uint32(k))
				}
			default:
				t.Fatalf("%+v", ev)
			}
			letter := unicode.ToLower(rune(c))
			if k&Ctrl != 0 && c < KeyEsc && rune(c) != letter {
				t.Fatalf("%v: with Ctrl letters are lower case", k)
			}
			if letter >= 'a' && letter <= 'z' && k&Ctrl == 0 && k&Shift != 0 {
				t.Fatalf("%v: the letter already tells", k)
			}
			if s := k.String(); s == "" || strings.Contains(s, "unknown") {
				t.Fatalf("key %#x is called %q", uint32(k), s)
			}
			if r := k.Rune(); r != 0 && (k&mods != 0 || Key(r) != k) || r == 0 && k&mods == 0 && c < KeyEsc {
				t.Fatalf("%v types %q", k, r)
			}
		}
	})
}
