package ktui

import (
	"math"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// tape turns fuzzer input into decisions, so that coverage guidance applies to
// sequences of operations and not just to single values.
type tape struct {
	b []byte
}

func (t *tape) byte() int {
	if len(t.b) == 0 {
		return 0
	}
	c := t.b[0]
	t.b = t.b[1:]
	return int(c)
}

// num favours small numbers and the extremes where arithmetic overflows.
func (t *tape) num() int {
	switch c := t.byte(); {
	case c < 200:
		return c%48 - 8
	case c < 210:
		return math.MaxInt - c%3
	case c < 220:
		return math.MinInt + c%3
	default:
		return t.byte()<<8 | t.byte()
	}
}

func (t *tape) str() string {
	c := t.byte()
	if c&1 == 0 {
		return samples[c>>1%len(samples)]
	}
	n := min(c>>1, len(t.b))
	s := string(t.b[:n])
	t.b = t.b[n:]
	return s
}

func (t *tape) style() Style {
	color := func() Color {
		switch c := t.byte(); {
		case c < 100:
			return 0
		case c < 200:
			return Index(uint8(c))
		default:
			return RGB(uint32(t.byte()<<16 | t.byte()<<8 | c))
		}
	}
	return Style{color(), color(), Attr(t.byte() & t.byte() & 127)}
}

func (t *tape) event() Event {
	ev := Event{Kind: EventKey}
	switch c := t.byte(); {
	case c < 60:
		ev.Kind, ev.Key = EventMouse, MouseLeft+Key(c%9)
		ev.X, ev.Y = t.num(), t.num()
	case c < 80:
		ev.Kind, ev.Text = EventPaste, t.str()
	case c < 160:
		ev.Key = KeyEsc + Key(c%26)
	default:
		ev.Key = Key(t.byte())
	}
	if c := t.byte(); c > 128 {
		ev.Key |= Key(c&7) << 24
	}
	return ev
}

// checkBuffer verifies the invariants that the renderer relies on.
func checkBuffer(t *testing.T, s *Screen) {
	t.Helper()
	for i, c := range s.back {
		x := i % s.W
		w := 1
		switch {
		case c.r == tail:
			if x == 0 || s.back[i-1].r == tail || s.back[i-1].r == 0 || s.back[i-1].r < 0x80 && s.back[i-1].r > 0 {
				t.Fatalf("cell %d: orphaned tail", i)
			}
			if c.Style != s.back[i-1].Style {
				t.Fatalf("cell %d: two-tone wide character", i)
			}
			continue
		case c.r >= clusterLo:
			_, _, w = next(s.clusters[c.r-clusterLo])
		case c.r > 0:
			w = RuneWidth(c.r)
			if r, _, _ := next(string(c.r)); r != c.r {
				t.Fatalf("cell %d: %q is not what text would show", i, c.r)
			}
			if c.r <= ' ' || c.r >= 0x7f && c.r < 0xa0 || !utf8.ValidRune(c.r) {
				t.Fatalf("cell %d: unsafe rune %#x", i, c.r)
			}
		case c.r < 0:
			t.Fatalf("cell %d: rune %d", i, c.r)
		}
		if two := x+1 < s.W && s.back[i+1].r == tail; two != (w == 2) {
			t.Fatalf("cell %d: %q has width %d, tail %v", i, c.r, w, two)
		}
	}
}

// FuzzScreen draws arbitrary things in arbitrary places. After each frame the
// emulated terminal must match the buffer cell by cell.
func FuzzScreen(f *testing.F) {
	f.Add([]byte("\x14\x05\x00 seed"))
	f.Add([]byte("\x02\x02\x01\x05\x00\x00\x08\x08\x04\xff\xff\xff\xff\xff\x05\x05\x02"))
	f.Fuzz(func(t *testing.T, data []byte) {
		tp := &tape{data}
		w, h := tp.byte()%40, tp.byte()%10
		s := NewScreen(w, h)
		s.Colors = Colors(tp.byte() % 4)
		e := newEmulator(t, w, h)
		e.old, e.apart = len(data)%3 == 1, len(data)%3 == 2
		v := s.View()
		for frames := 0; len(tp.b) > 0 && frames < 50; {
			switch tp.byte() % 26 {
			case 0:
				out := s.Render(nil)
				if !utf8.Valid(out) {
					t.Fatalf("invalid UTF-8 in %q", out)
				}
				e.write(string(out))
				checkBuffer(t, s)
				e.check(s)
				frames++
			case 1:
				s.Clear()
			case 2:
				w, h = tp.byte()%40, tp.byte()%10
				s.Resize(w, h)
				e = newEmulator(t, w, h)
				e.old, e.apart = len(data)%3 == 1, len(data)%3 == 2
				v = s.View()
			case 3:
				v = s.View()
			case 4:
				v = v.Sub(tp.num(), tp.num(), tp.num(), tp.num())
			case 5:
				v.CutTop(tp.num())
			case 6:
				v = v.CutBottom(tp.num())
			case 7:
				v.CutLeft(tp.num())
			case 8:
				v = v.CutRight(tp.num())
			case 9:
				v = v.Col(tp.byte()%5, 5)
			case 10:
				v = v.Row(tp.byte()%3, 3)
			case 11:
				v = v.Inset(tp.byte()%5-1, tp.byte()%5-1)
			case 12:
				v = v.Center(tp.num(), tp.num())
			case 13:
				v = v.Paint(tp.style())
			case 14:
				v = v.Box(Heavy, tp.style(), tp.str())
			case 15:
				v.Cursor(tp.num(), tp.num())
			case 16:
				v.Set(tp.num(), tp.num(), tp.style(), rune(int32(tp.byte())<<13|int32(tp.byte())<<5^int32(tp.byte())))
			case 17:
				v.Text(tp.style(), tp.str(), tp.num())
			case 18:
				v.PrintRight(tp.num(), tp.style(), tp.str())
			case 19:
				v.PrintCenter(tp.num(), tp.style(), tp.str())
			case 20:
				v.Gauge(tp.style(), math.Float64frombits(uint64(tp.byte())<<56|uint64(tp.byte())<<48))
			case 21:
				v.Spark(tp.style(), []float64{math.NaN(), math.Inf(tp.byte() - 9), float64(tp.num()), 3}, float64(tp.num()))
			case 22, 23:
				if h > 0 {
					shift(s, tp.byte()%h, tp.byte()%(h+1), tp.byte()%7-3)
				}
			default:
				v.Print(tp.num(), tp.num(), tp.style(), tp.str())
			}
			if v.W < 0 || v.H < 0 || v.x < 0 || v.y < 0 || v.s != nil && (v.x+v.W > s.W || v.y+v.H > s.H) {
				t.Fatalf("view escaped from the screen: %+v", v)
			}
		}
	})
}

// FuzzWidgets feeds widgets arbitrary state, data and events.
func FuzzWidgets(f *testing.F) {
	f.Add([]byte("\x14\x05 some seed to begin with"))
	f.Fuzz(func(t *testing.T, data []byte) {
		tp := &tape{data}
		s := NewScreen(tp.byte()%30, tp.byte()%8)
		var (
			l     List
			tb    Table
			tr    Tree
			pk    Picker
			pg    Pager
			bar   Progress
			in    Input
			ta    TextArea
			vp    Viewport
			md    Markdown
			roots []*Node
			all   []*Node
			items []string
			text  string
		)
		inputs := []func(Event) bool{l.Handle, tb.Handle, tr.Handle, pk.Handle, pg.Handle, in.Handle, ta.Handle, vp.Handle, md.Handle}
		for steps := 0; len(tp.b) > 0 && steps < 100; steps++ {
			switch tp.byte() % 24 {
			case 0:
				tb.Cols = append(tb.Cols, Column{Title: tp.str(), Width: tp.num(), Right: tp.byte()&1 == 0})
			case 1:
				l = List{Cursor: tp.num(), top: tp.num(), Height: tp.num()}
			case 2:
				in = Input{Text: tp.str(), Pos: tp.num(), Mask: rune(tp.byte()%4-1) * '•', Limit: tp.num(), Suggest: samples}
			case 3:
				l.Move(tp.num())
			case 4:
				s.Resize(tp.byte()%30, tp.byte()%8)
			case 5:
				ta = TextArea{Text: tp.str(), Pos: tp.num(), Limit: tp.num(), Numbers: tp.byte()&1 == 0}
			case 6:
				ta.Select(tp.num(), tp.num())
			case 7:
				vp = Viewport{Top: tp.num(), Left: tp.num(), Wrap: tp.byte()&1 == 0, Numbers: tp.byte()&1 == 0, Follow: tp.byte()&1 == 0}
				md = Markdown{Viewport: vp, Code: Style{Attr: Attr(tp.num())}}
			case 8:
				text += tp.str() + "\n"
			case 9:
				if q := tp.str(); q != "" && utf8.ValidString(q) {
					vp.Highlight(regexp.MustCompile(regexp.QuoteMeta(q)).FindAllStringIndex(text, -1))
					md.Highlight(vp.marks)
				}
			case 10:
				vp.Next(tp.num())
				md.Next(tp.num())
			case 11:
				items = append(items, tp.str())
				pk.Update(len(items), func(i int) string { return items[i] })
			case 12:
				n := &Node{Text: tp.str(), Open: tp.byte()&1 == 0}
				if k := tp.byte(); k < len(all) {
					all[k].Kids = append(all[k].Kids, n)
				} else {
					roots = append(roots, n)
				}
				all = append(all, n)
			case 13:
				pg = Pager{Page: tp.num(), PerPage: tp.num()}
			case 14:
				roots, all, items, text = nil, nil, nil, ""
				pk.Update(0, nil)
			default:
				ev := tp.event()
				for _, h := range inputs {
					h(ev)
				}
				if in.Pos < 0 || in.Pos > len(in.Text) || ta.Pos < 0 || ta.Pos > len(ta.Text) {
					t.Fatalf("cursor out of range: %+v %+v", in, ta)
				}
				if tp.byte()&3 == 0 { // the program changes things
					in.Text, ta.Text = tp.str(), tp.str()
				}
				ta.Selected()
				ta.Cursor()
				ta.Lines(tp.num())
				if i := pk.Index(); i >= len(items) {
					t.Fatalf("item %d of %d", i, len(items))
				}
				if tp.byte()&1 == 0 {
					continue // no frame between events
				}
			}

			s.Clear()
			v := s.View()
			focused := v.CutTop(1)
			in.Draw(focused, true)
			if focused.W > 0 && focused.H > 0 && s.curY != 0 {
				t.Fatalf("text cursor out of sight: %+v", in)
			}
			bar.Draw(v, float64(tp.num())/16)
			n := max(tp.num(), 0)
			seen := false
			l.Draw(v.CutLeft(10), n, func(r View, i int) {
				if i < 0 || i >= n {
					t.Fatalf("row %d of %d", i, n)
				}
				seen = seen || i == l.Cursor
				r.Print(0, 0, Style{}, "row")
			})
			if n > 0 && l.view.H > 0 && !seen {
				t.Fatalf("list cursor out of sight: %+v", l)
			}
			tb.Draw(v, n, func(c View, i, j int) {
				if i < 0 || i >= n || j < 0 || j >= len(tb.Cols) {
					t.Fatalf("cell %d,%d", i, j)
				}
				c.Print(0, 0, Style{}, "cell")
			})
			tr.Draw(v, roots)
			pk.Draw(v, nil)
			if from, to := pg.Bounds(n); from < 0 || to < from || to > n || n > 0 && from == to {
				t.Fatalf("page %d to %d of %d", from, to, n)
			}
			pg.Draw(v)
			vp.Draw(v, text)
			if vp.Top < 0 || vp.Top >= len(vp.lines.at) {
				t.Fatalf("scrolled to %d of %d", vp.Top, len(vp.lines.at))
			}
			md.Draw(v, text)
			if md.Top < 0 || md.Top >= len(md.lines.at) {
				t.Fatalf("scrolled to %d of %d", md.Top, len(md.lines.at))
			}
			s.curY = -1
			ta.Draw(v, true)
			if v.W > 0 && v.H > 0 && s.curY < 0 {
				t.Fatalf("text area cursor out of sight: %+v", ta)
			}
			checkBuffer(t, s)
		}
	})
}

// model is the most straightforward text editor possible: a slice of characters.
type model struct {
	text     []string
	pos, sel int // sel is -1 if nothing is selected
}

func modelOf(s string) (m model) {
	for s != "" {
		_, n, _ := next(s)
		if strings.HasPrefix(s, "\r\n") {
			n = 2
		}
		m.text, s = append(m.text, s[:n]), s[n:]
	}
	m.sel = -1
	return m
}

func (m *model) cut(a, b int) {
	if m.sel >= 0 && m.sel != m.pos {
		a, b = min(m.sel, m.pos), max(m.sel, m.pos)
	}
	m.text = append(m.text[:a:a], m.text[b:]...)
	m.pos, m.sel = a, -1
}

func (m *model) edge(d int) int { // where the line begins or ends
	p := m.pos
	breaks := func(s string) bool { return strings.HasSuffix(s, "\n") }
	for d < 0 && p > 0 && !breaks(m.text[p-1]) || d > 0 && p < len(m.text) && !breaks(m.text[p]) {
		p += d
	}
	return p
}

func (m *model) press(k Key) {
	n := len(m.text)
	if m.sel == m.pos {
		m.sel = -1
	}
	left, right := max(m.pos-1, 0), min(m.pos+1, n)
	move := func(to int) {
		switch {
		case k&Shift == 0:
			m.sel = -1
		case m.sel < 0:
			m.sel = m.pos
		}
		m.pos = to
	}
	switch k &^ Shift {
	case KeyLeft:
		if m.sel >= 0 && k&Shift == 0 {
			left = min(m.sel, m.pos)
		}
		move(left)
	case KeyRight:
		if m.sel >= 0 && k&Shift == 0 {
			right = max(m.sel, m.pos)
		}
		move(right)
	case KeyHome:
		move(m.edge(-1))
	case KeyEnd:
		move(m.edge(1))
	case Ctrl | KeyHome:
		move(0)
	case Ctrl | KeyEnd:
		move(n)
	case KeyBackspace:
		m.cut(left, m.pos)
	case KeyDelete:
		m.cut(m.pos, right)
	case Ctrl | 'k':
		m.cut(m.pos, max(m.edge(1), min(right, m.edge(1)+1)))
	default:
		c := string(k.Rune())
		if k == KeyEnter {
			c = "\n"
		}
		if m.sel >= 0 {
			m.cut(m.pos, m.pos)
		}
		m.text = append(m.text[:m.pos:m.pos], append([]string{c}, m.text[m.pos:]...)...)
		m.pos++
	}
}

// FuzzTextArea compares the editor with the model, without combining characters
// since those may join with what is around them.
func FuzzTextArea(f *testing.F) {
	f.Add("one~two~~世~", []byte("\x03\x0a\x06\x06\x02\x06\x01\x08\x4a\x4b\x4c\x05\x4d\x4e\x40\x41"))
	f.Add("hello\nworld", []byte("\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c\x0d\x0e"))
	keys := []Key{KeyLeft, KeyRight, KeyHome, KeyEnd, Ctrl | KeyHome, Ctrl | KeyEnd, KeyBackspace, KeyDelete, Ctrl | 'k',
		KeyEnter, 'a', ' ', '世', Shift | KeyLeft, Shift | KeyRight, Shift | KeyHome, Shift | KeyEnd, KeyLeft, KeyRight}
	f.Fuzz(func(t *testing.T, text string, presses []byte) {
		text = strings.Map(func(r rune) rune {
			if r != '\n' && (r < ' ' || r > 0x2ff && r < 0x4e00 || r > 0x9fff) {
				return -1
			}
			return r
		}, text)
		text = strings.ReplaceAll(text, "~", "\r\n")
		s := NewScreen(9, 4)
		ta, m := TextArea{Text: text}, modelOf(text)
		for i, p := range presses[:min(len(presses), 200)] {
			k := keys[int(p)%len(keys)]
			ta.Handle(key(k))
			m.press(k)
			if want := strings.Join(m.text, ""); ta.Text != want {
				t.Fatalf("press %d, %v: text is %q, want %q", i, k, ta.Text, want)
			}
			if want := len(strings.Join(m.text[:m.pos], "")); ta.Pos != want {
				t.Fatalf("press %d, %v: cursor at %d, want %d in %q", i, k, ta.Pos, want, ta.Text)
			}
			if p&0x40 != 0 {
				s.Clear()
				ta.Draw(s.View(), true)
				if s.curY < 0 {
					t.Fatal("cursor out of sight")
				}
				// Clicking on the cursor must not move it, unless it is where
				// a line was wrapped.
				before := ta
				ta.Handle(Event{Kind: EventMouse, Key: MouseLeft, X: s.curX, Y: s.curY})
				if ta.Pos != before.Pos {
					t.Fatalf("cursor drawn at %d,%d is %d, clicking there gives %d", s.curX, s.curY, before.Pos, ta.Pos)
				}
				ta.anchor = before.anchor
			}
		}
	})
}

// FuzzFuzzy checks that what is marked as matching spells the pattern.
func FuzzFuzzy(f *testing.F) {
	f.Add("fb", "FooBar")
	f.Add("é", "xÉ")
	f.Fuzz(func(t *testing.T, pattern, s string) {
		var got []rune
		last := -1
		score, ok := fuzzy(pattern, s, func(i int) {
			if i <= last {
				t.Fatal("matches are out of order")
			}
			last = i
			r, _ := utf8.DecodeRuneInString(s[i:])
			got = append(got, fold(r))
		})
		if again, ok2 := Fuzzy(pattern, s); again != score || ok2 != ok {
			t.Fatal("not consistent")
		}
		if want := strings.Map(fold, pattern); ok && string(got) != want {
			t.Fatalf("%q in %q: matched %q", want, s, string(got))
		}
		if self, ok := Fuzzy(s, s); !ok || s != "" && self < 2000 {
			t.Fatalf("%q does not match itself: %d", s, self)
		}
		scr := NewScreen(20, 1)
		scr.View().PrintMatch(0, 0, Style{}, Style{Attr: Bold}, s, pattern)
		checkBuffer(t, scr)
	})
}

// FuzzDecoder checks that how reads split the input makes no difference.
func FuzzDecoder(f *testing.F) {
	for _, tc := range inputs {
		f.Add([]byte(tc.in), uint64(0xa5))
	}
	f.Fuzz(func(t *testing.T, in []byte, cuts uint64) {
		whole := &decoder{}
		whole.feed(in)
		want := strings.TrimSpace(decode(whole, false) + " " + decode(whole, true))
		if whole.partial() {
			t.Fatal("input left over")
		}
		if len(in) > 256 {
			return // overlong sequences are given up on at a read boundary
		}
		split := &decoder{}
		var got []string
		for i, c := range in {
			split.feed([]byte{c})
			if cuts>>(i%64)&1 != 0 {
				got = append(got, decode(split, false))
			}
		}
		got = append(got, decode(split, false), decode(split, true))
		if s := strings.Join(strings.Fields(strings.Join(got, " ")), " "); s != strings.Join(strings.Fields(want), " ") {
			t.Fatalf("%q in pieces: got %s, want %s", in, s, want)
		}
	})
}

// FuzzWrap checks that wrapping loses nothing but the spaces and line breaks it
// breaks at, always ends, and never makes a line too wide.
func FuzzWrap(f *testing.F) {
	for i, s := range samples {
		f.Add(s+" "+s+"\n"+s, i)
	}
	f.Fuzz(func(t *testing.T, s string, w int) {
		w %= 20
		squeeze := strings.NewReplacer(" ", "", "\n", "").Replace
		var all strings.Builder
		for line, rest := Wrap(s, w); ; line, rest = Wrap(rest, w) {
			if _, n, _ := next(line + "x"); Width(line) > w && n < len(line) && Width(line[n:]) > 0 {
				t.Fatalf("line %q is wider than %d", line, w)
			}
			all.WriteString(line)
			if rest == "" {
				break
			}
			if len(rest) >= len(s) {
				t.Fatalf("no progress on %q", s)
			}
		}
		if squeeze(all.String()) != squeeze(s) {
			t.Fatalf("wrapped %q into %q", s, all.String())
		}
	})
}
