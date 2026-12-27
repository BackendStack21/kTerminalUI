package ktui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Checks of documented promises against simple models, one widget at a time.

func FuzzModelLayoutSums(f *testing.F) {
	f.Add(120, 40, 7, 3, 5)
	f.Add(3, 2, 200, -1, 9)
	f.Fuzz(func(t *testing.T, w, h, n, a, b int) {
		w, h, n = w&511, h&255, 1+n&1023
		v := NewScreen(w, h).View()
		r := v
		l, rr := r.CutLeft(a), r.CutRight(b)
		if l.W+r.W+rr.W != w || l.x != 0 || rr.W > 0 && rr.x != r.x+r.W || r.W > 0 && r.x != l.W {
			t.Fatal(l, r, rr)
		}
		sw, sh := 0, 0
		for i := 0; i < n; i++ {
			sw, sh = sw+v.Col(i, n).W, sh+v.Row(i, n).H
		}
		if sw != w || sh != h {
			t.Fatal(sw, sh)
		}
		for _, i := range []int{-1, n, a, b} {
			if c := v.Col(i, n); (i < 0 || i >= n) && i > -1<<20 && i < 1<<20 && c.W != 0 {
				t.Fatalf("Col(%d, %d) of %d: %+v", i, n, w, c)
			}
		}
		if in := v.Inset(a, b); in.W < 0 || in.H < 0 || in.x < 0 || in.x+in.W > w || in.y+in.H > h {
			t.Fatal(in)
		}
	})
}

// The header of a column is above its cells, columns do not overlap, one blank
// separates them, flexible ones are equal up to one and use up all of the space.
func FuzzModelTable(f *testing.F) {
	f.Add([]byte{40, 9, 3, 5, 0, 0, 20, 1, 2, 3})
	f.Add([]byte{40, 9, 4, 5, 0, 9, 0, 3, 1, 2, 3})
	f.Fuzz(func(t *testing.T, data []byte) {
		tp := &tape{data}
		s := NewScreen(1+tp.byte()%80, 1+tp.byte()%12)
		v := s.View()
		var tb Table
		fixed, flex := 0, 0
		for i := tp.byte() % 7; i > 0; i-- {
			w := tp.byte() % 20
			if w < 7 {
				w = 0
				flex++
			}
			fixed += w
			tb.Cols = append(tb.Cols, Column{Title: "T", Width: w, Right: tp.byte()&1 == 0})
		}
		for step := 0; step < 10; step++ {
			n := tp.byte() % 30
			cells := map[int][]View{}
			s.Clear()
			tb.Draw(v, n, func(c View, row, col int) {
				if len(cells[row]) != col {
					t.Fatalf("column %d of row %d is drawn after %d", col, row, len(cells[row]))
				}
				cells[row] = append(cells[row], c)
			})
			if want := min(n, v.H-1); len(cells) != want && len(tb.Cols) > 0 {
				t.Fatalf("%d rows, not %d", len(cells), want)
			}
			width := v.W
			if n > v.H-1 && v.H > 1 && v.W > 1 {
				width--
			}
			for _, row := range cells {
				lo, hi, end := 1<<30, 0, 0
				for i, c := range row {
					if c.W > 0 && c.x != end || c.x+c.W > width {
						t.Fatalf("column %d at %d+%d, the last one ends at %d, width %d", i, c.x, c.W, end, width)
					}
					end = c.x + c.W + 1
					if want := tb.Cols[i].Width; want == 0 {
						lo, hi = min(lo, c.W), max(hi, c.W)
					} else if c.W > want || c.W < want && c.x+c.W != width && c.W != 0 {
						t.Fatalf("column %d is %d wide, not %d", i, c.W, want)
					}
					if c.W > 0 { // the title is above it
						x := c.x
						if tb.Cols[i].Right {
							x += c.W - 1
						}
						if s.back[x].r != 'T' {
							t.Fatalf("no title at %d:\n%s", x, s)
						}
					}
				}
				if flex > 0 && fixed+len(tb.Cols)-1+flex <= width {
					if hi-lo > 1 || end-1 != width {
						t.Fatalf("flexible columns are %d to %d wide, %d of %d used", lo, hi, end-1, width)
					}
				}
			}
			tb.Handle(tp.event())
		}
	})
}

func FuzzModelPagerDraw(f *testing.F) {
	f.Add(7, 3, 40, 9)
	f.Fuzz(func(t *testing.T, page, per, n, w int) {
		n, w = n&4095, w&127
		p := Pager{Page: page, PerPage: per}
		p.Bounds(n)
		s := NewScreen(w, 1)
		p.Draw(s.View())
		out := strings.TrimRight(s.String(), "\n")
		switch pages := p.Pages(); {
		case pages <= w:
			if strings.Count(out, "●") != 1 || strings.Count(out, "○") != pages-1 || strings.Index(out, "●") != p.Page*len("○") {
				t.Fatalf("page %d of %d: %q", p.Page, pages, out)
			}
		default:
			if want := fmt.Sprintf("%d/%d", p.Page+1, pages); out != want[:min(w, len(want))] {
				t.Fatalf("%q, not %q", out, want)
			}
		}
	})
}

// What Help shows on one line are whole bindings, in order and enabled ones only,
// and an ellipsis if and only if some are missing and there is room for it.
func FuzzModelHelp(f *testing.F) {
	f.Add([]byte{30, 3, 1, 5, 2, 9, 100, 4, 7, 8, 9})
	f.Fuzz(func(t *testing.T, data []byte) {
		tp := &tape{data}
		s := NewScreen(tp.byte()%60, 1+tp.byte()%5)
		var groups [][]Binding
		var want []string
		full := tp.byte()&1 == 0
		for g := tp.byte() % 4; g > 0; g-- {
			var bs []Binding
			for k := tp.byte() % 4; k > 0; k-- {
				b := Bind(fmt.Sprintf("do%d", tp.byte()%50), Key('a'+tp.byte()%26))
				if tp.byte()&3 == 0 {
					b.Keys = append(b.Keys, KeyUp, KeyF1+Key(tp.byte()%12))
				}
				if b.Disabled = tp.byte()&3 == 0; !b.Disabled {
					want = append(want, b.label()+" "+b.Help)
				}
				bs = append(bs, b)
			}
			groups = append(groups, bs)
		}
		Help{Full: full}.Draw(s.View(), groups...)
		out := s.String()
		if full {
			return
		}
		line, _, _ := strings.Cut(out, "\n")
		body, more := strings.CutSuffix(line, " …")
		var got []string
		if body != "" {
			got = strings.Split(body, " • ")
		}
		if len(got) > len(want) || !slices.Equal(got, want[:len(got)]) {
			t.Fatalf("%q shows %q of %q", out, got, want)
		}
		if room := Width(body)+2 <= s.W; len(got) < len(want) && room != more || len(got) == len(want) && more {
			t.Fatalf("%q in %d columns: %d of %d, ellipsis %v", line, s.W, len(got), len(want), more)
		}
	})
}

// A timer counts down and what a stopwatch says never decreases except by Reset.
func FuzzModelClock(f *testing.F) {
	f.Add([]byte{1, 2, 3, 0, 4, 1, 2, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		tm := Timer{Timeout: time.Duration(len(data)) * 50 * time.Microsecond}
		last, running := time.Duration(0), false
		for _, c := range data[:min(len(data), 50)] {
			switch c % 6 {
			case 0:
				tm.Start()
				running = true
			case 1:
				tm.Stop()
				running = false
			case 2:
				tm.Toggle()
				running = !running
			case 3:
				if tm.Reset(); !running && tm.Elapsed() != 0 {
					t.Fatal("not reset")
				}
				last = 0
			default:
				time.Sleep(20 * time.Microsecond)
			}
			e := tm.Elapsed()
			if tm.Running() != running || e < last || !running && tm.Elapsed() != e {
				t.Fatal(running, e, last)
			}
			last = e
			if l := tm.Left(); l < 0 || l > tm.Timeout || tm.Done() != (tm.Left() == 0) && tm.Done() == (l == 0 && !running) {
				t.Fatal(l)
			}
		}
	})
}

func FuzzModelSpinnerProgress(f *testing.F) {
	f.Add(int64(5), 3, int64(100), 0.5, uint8(20))
	f.Fuzz(func(t *testing.T, at int64, n int, every int64, frac float64, w uint8) {
		sp := Spinner{Every: time.Duration(every)}
		for i := 0; i < n&7; i++ {
			sp.Frames = append(sp.Frames, string(rune('a'+i)))
		}
		if fr := sp.Frame(time.Unix(0, at)); fr == "" != (n&7 == 0) {
			t.Fatalf("%q", fr)
		}
		s := NewScreen(int(w), 1)
		p := Progress{From: Red, To: Blue}
		p.Draw(s.View(), frac)
		filled, label := 0, ""
		for _, c := range s.back {
			switch {
			case c.r >= '▉' && c.r <= '▏' || c.r == '█':
				filled += 8 - int(c.r-'█')
			case c.r > ' ' && c.r < 127:
				label += string(c.r)
			}
		}
		if frac = min(max(frac, 0), 1); frac != frac {
			frac = 0
		}
		if room := max(int(w)-5, 0); filled != int(frac*float64(room*8)+0.5) {
			t.Fatalf("%v of %d: %d eighths", frac, room, filled)
		}
		if w >= 5 && (label == "100%") != (frac == 1) {
			t.Fatalf("%v is shown as %s", frac, label)
		}
	})
}

// The nodes change in any way between drawing and events, and several events
// come between two frames.
func FuzzModelTree(f *testing.F) {
	for i := 0; i < 20; i++ {
		f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8, byte(i), 200, byte(i * 11), 100, 3, 90, 200, 91, 4, 5, 6, 92, 7, byte(i), 8, 9, 0, 1, 2, 3})
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		tp := &tape{data}
		id := 0
		all := []*Node{}
		parent := map[*Node]*Node{}
		root := &Node{Open: true}
		add := func(p *Node) {
			id++
			n := &Node{Text: fmt.Sprint(id), Open: tp.byte()&1 == 0}
			at := tp.byte() % (len(p.Kids) + 1)
			p.Kids = slices.Insert(slices.Clone(p.Kids), at, n)
			parent[n] = p
			all = append(all, n)
		}
		for i := 0; i < 10; i++ {
			add(append(all, root)[tp.byte()%(len(all)+1)])
		}
		var visible func(n []*Node) []*Node
		visible = func(nodes []*Node) (vs []*Node) {
			for _, n := range nodes {
				if vs = append(vs, n); n.Open {
					vs = append(vs, visible(n.Kids)...)
				}
			}
			return vs
		}
		s := NewScreen(30, 1+tp.byte()%25)
		var tr Tree
		for step := 0; step < 40 && len(tp.b) > 0; step++ {
			was, wasAt := tr.Current(), tr.Cursor
			for k := tp.byte() % 3; k > 0; k-- {
				switch pick := append(all, root)[tp.byte()%(len(all)+1)]; tp.byte() % 3 {
				case 0:
					add(pick)
				case 1:
					pick.Open = !pick.Open
				case 2:
					if p := parent[pick]; p != nil {
						p.Kids = slices.DeleteFunc(slices.Clone(p.Kids), func(n *Node) bool { return n == pick })
					}
				}
			}
			root.Open = true
			vis := visible(root.Kids)
			s.Clear()
			shown := []*Node{}
			tr.Row = func(_ View, n *Node) { shown = append(shown, n) }
			tr.Draw(s.View(), root.Kids)
			if was != nil && slices.Contains(vis, was) && tr.Current() != was {
				t.Fatalf("cursor was on %s in row %d, now on %s", was.Text, wasAt, tr.Current().Text)
			}
			if len(vis) > 0 && (tr.Current() != vis[tr.Cursor] || !slices.Contains(shown, tr.Current())) {
				t.Fatal("cursor is out of sight")
			}
			if len(shown) != min(len(vis), s.H) || len(shown) > 0 && !slices.Equal(shown, vis[tr.top:tr.top+len(shown)]) {
				t.Fatal("wrong nodes shown")
			}
			for i := range shown { // the marks and lines, compared with a naive drawing
				n, line := shown[i], ""
				if len(n.Kids) > 0 {
					line = "▸ "
					if n.Open {
						line = "▾ "
					}
				}
				for d, m := 0, n; parent[m] != root; m, d = parent[m], d+1 {
					sib := parent[m].Kids
					last := sib[len(sib)-1] == m
					g := map[bool]string{true: "╰ ", false: "├ "}[last]
					if d > 0 {
						g = map[bool]string{true: "  ", false: "│ "}[last]
					}
					line = g + line
				}
				width := 30
				if len(vis) > s.H {
					width-- // for the scrollbar
				}
				got := []rune(strings.Split(s.String(), "\n")[i])
				got = got[:min(len(got), width)]
				if strings.TrimRight(string(got), " ") != strings.TrimRight(string([]rune(line)[:min(width, utf8.RuneCountInString(line))]), " ") {
					t.Fatalf("got %q, want %q", string(got), line)
				}
			}
			before := tr.Current()
			ev := tp.event()
			used := tr.Handle(ev)
			if !used && tr.Current() != before {
				t.Fatalf("%v is unused but moved", ev)
			}
			if c := tr.Current(); c != nil && !slices.Contains(visible(root.Kids), c) {
				t.Fatal("cursor on hidden node")
			}
			if ev.Key == KeyLeft && before != nil && before == tr.Current() && parent[before] != root && !(len(before.Kids) > 0) {
				t.Fatal("Left did not go to the parent")
			}
		}
	})
}

func FuzzModelFilePicker(f *testing.F) {
	for i := 0; i < 12; i++ {
		f.Add([]byte{byte(i), 3, 1, 2, 5, 3, 4, 9, 100, 200, byte(i * 21), 90, 100, 101, 97, 98, 120, 130, 99, byte(i), 92, 81, 80, 98, 99})
	}
	names := []string{"a.go", "B.GO", ".hid", "ü.txt", "x\ny", "\xff\xfe", "sub", ".git", "sp ace", "..x", "世界.go", "-", "…", "~", "a.go.bak"}
	f.Fuzz(func(t *testing.T, data []byte) {
		tp := &tape{data}
		root := t.TempDir()
		dirs := []string{root}
		for i := 0; i < 8; i++ {
			p := filepath.Join(dirs[tp.byte()%len(dirs)], names[tp.byte()%len(names)])
			switch tp.byte() % 4 {
			case 0, 1:
				if os.Mkdir(p, 0o755) == nil {
					dirs = append(dirs, p)
				}
			case 2:
				os.WriteFile(p, make([]byte, tp.byte()*37), 0o600)
			case 3:
				os.Symlink(dirs[tp.byte()%len(dirs)], p) // may form a cycle
			}
		}
		fp := FilePicker{Dir: root, Hidden: tp.byte()&1 == 0, Dirs: tp.byte()&3 == 0}
		if tp.byte()&1 == 0 {
			fp.Ext = []string{".go"}
		}
		s := NewScreen(20+tp.byte()%40, 2+tp.byte()%8)
		for step := 0; step < 25 && len(tp.b) > 0; step++ {
			if tp.byte()&3 != 0 || step == 0 {
				s.Clear()
				fp.Draw(s.View())
				checkBuffer(t, s)
			}
			at, dir := fp.Path(), fp.Dir
			ev := Event{Kind: EventKey, Key: []Key{KeyDown, KeyUp, KeyRight, KeyEnter, KeyLeft, KeyBackspace, ' ', KeyEnd, KeyHome, 'x'}[tp.byte()%10]}
			if !strings.HasPrefix(fp.Dir+"/", root+"/") || fp.Dir == root && (ev.Key == KeyLeft || ev.Key == KeyBackspace) {
				continue
			}
			used := fp.Handle(ev)
			if fp.Err != nil {
				t.Fatal(fp.Err)
			}
			info, _ := os.Stat(at)
			isDir := at != "" && info != nil && info.IsDir()
			switch ev.Key {
			case KeyRight, KeyEnter:
				if isDir && step > 0 && at != "" && fp.Dir != at {
					t.Fatalf("in %q, not %q", fp.Dir, at)
				}
			case KeyLeft, KeyBackspace:
				if fp.Dir != filepath.Dir(dir) {
					t.Fatalf("in %q after %q", fp.Dir, dir)
				}
				if b := filepath.Base(dir); (fp.Hidden || b[0] != '.') && fp.Path() != dir {
					t.Fatalf("cursor on %q, came from %q", fp.Path(), dir)
				}
			case ' ':
				if used != (fp.Dirs && isDir) {
					t.Fatalf("Space used %v on %q", used, at)
				}
			}
			if p := fp.Picked; p != "" {
				info, err := os.Stat(p)
				if err != nil && !isLink(p) || err == nil && info.IsDir() != fp.Dirs || p != at || !fp.Hidden && filepath.Base(p)[0] == '.' ||
					!fp.Dirs && len(fp.Ext) > 0 && !strings.HasSuffix(strings.ToLower(p), ".go") {
					t.Fatalf("picked %q at %q: %v", p, at, err)
				}
				fp.Picked = ""
			}
			seen := false // directories come first
			for i := len(fp.entries) - 1; i >= 0; i-- {
				if d := fp.entries[i].IsDir(); seen && !d {
					t.Fatal("not sorted")
				} else if d {
					seen = true
				}
				if fp.entries[i].Name()[0] == '.' && !fp.Hidden {
					t.Fatal("hidden file shown")
				}
			}
		}
	})
}

func isLink(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

// Where spans and marks end up on the screen, compared with a naive drawing.
func FuzzModelViewport(f *testing.F) {
	for i := 0; i < 20; i++ {
		f.Add([]byte{12, 4, byte(i), 0, 0, 40, byte(i * 3), 5, 3, 9, 1, 200, 4, 5, 6, 100, 3, 2, 90, 1, 4, 5, 6, 7, 8, 9, 10, 120, 3, 4})
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		tp := &tape{data}
		s := NewScreen(1+tp.byte()%20, 1+tp.byte()%6)
		text := func() string {
			var b strings.Builder
			for n := tp.byte() % 60; n > 0; n-- {
				b.WriteString([]string{"a", "b", "c", " ", "\n", "世", "é", "e\u0301", "\r\n"}[tp.byte()%9])
			}
			return b.String()
		}
		p := Viewport{Wrap: tp.byte()&1 == 0, Follow: tp.byte()&3 == 0}
		txt := text()
		num, top := 0, 0
		for step := 0; step < 8 && len(tp.b) > 0; step++ {
			var spans [][]Span
			for range strings.Split(txt, "\n") {
				a := tp.byte() % 10
				b := a + tp.byte()%6
				spans = append(spans, []Span{{a, b, Style{Fg: Red}}, {b, b + tp.byte()%5, Style{Fg: Blue}}})
			}
			p.Spans = func(l int) []Span {
				if l < 0 || l >= len(spans) {
					t.Fatalf("line %d of %d", l, len(spans))
				}
				return spans[l]
			}
			var marks [][]int
			for at := tp.byte() % 9; at < len(txt); at += 1 + tp.byte()%20 {
				end := min(at+tp.byte()%5, len(txt))
				marks = append(marks, []int{at, end})
				at = end
			}
			p.UpdateHighlight(marks)
			if cur, n := p.Highlighted(); n != len(marks) || cur < 0 || cur >= max(n, 1) || step > 0 && cur != max(min(num, n-1), 0) {
				t.Fatalf("highlight %d of %d, was %d", cur, n, num)
			}
			follow := p.Follow && (step == 0 || p.AtEnd())
			s.Clear()
			p.Draw(s.View(), txt)
			if !follow && step > 0 && p.Top != min(top, max(p.Lines()-s.H, 0)) {
				t.Fatalf("UpdateHighlight scrolled from %d to %d", top, p.Top)
			}
			begins := []int{0}
			for i := range txt {
				if txt[i] == '\n' {
					begins = append(begins, i+1)
				}
			}
			for y := 0; y < s.H && p.Top+y < p.Lines(); y++ {
				l := p.lines.at[p.Top+y]
				x := -p.Left
				for i := l.start; i < l.end; {
					_, n, w := next(txt[i:l.end])
					want := Style{}
					for _, sp := range spans[l.num] {
						from, to := begins[l.num]+sp.From, begins[l.num]+sp.To
						if from < i+n && to > i && to > from && want == (Style{}) { // the first one gets what is in two
							want.Fg = sp.Style.Fg
						}
					}
					for k, m := range marks {
						if m[0] < i+n && m[1] > i && m[1] > m[0] {
							want = Style{Attr: Reverse}
							if k == p.mark {
								want.Attr |= Bold | Underline
							}
							break // the first one gets what is in two
						}
					}
					if x >= 0 && x+w <= s.W && w > 0 {
						if c := s.back[y*s.W+x]; c.r != 0 && c.Style != want {
							t.Fatalf("%q at %d (%d,%d) is %+v, want %+v; spans %v marks %v current %d", txt, i, x, y, c, want, spans[l.num], marks, p.mark)
						}
					}
					i, x = i+n, x+w
				}
			}
			ev := tp.event()
			p.Handle(ev)
			if tp.byte()&1 == 0 && len(marks) > 0 {
				d := tp.num()
				was := p.mark
				if d > -1000 && d < 1000 {
					p.Next(d)
					if p.mark != ((was+d)%len(marks)+len(marks))%len(marks) {
						t.Fatal("Next")
					}
				}
				s.Clear()
				p.Draw(s.View(), txt)
				if l := p.lines.find(marks[p.mark][0]); l < p.Top || l >= p.Top+s.H {
					if d > -1000 && d < 1000 {
						t.Fatalf("highlight %v on line %d is not visible from %d", marks[p.mark], l, p.Top)
					}
				}
			}
			num, top = p.mark, p.Top
			switch tp.byte() % 3 {
			case 0:
				if at := p.AtEnd(); true {
					txt += "\n" + text()
					if p.Follow && at {
						q := p
						q.Spans, q.marks = nil, nil
						q.Draw(NewScreen(s.W, s.H).View(), txt)
						if !q.AtEnd() {
							t.Fatal("does not follow")
						}
					}
				}
			case 1:
				txt = text()
			}
		}
	})
}

func FuzzModelKeyNames(f *testing.F) {
	f.Add(uint32('a'), uint32('A'))
	f.Add(uint32(Ctrl|'c'), uint32(Ctrl|KeyF1))
	f.Fuzz(func(t *testing.T, a, b uint32) {
		ok := func(k Key) bool {
			c := k &^ mods
			return k < 1<<27 && c >= ' ' && c != 0x7f && !(c > 0x7f && c < 0xa0) && c <= WheelRight && (c >= KeyEsc || utf8.ValidRune(rune(c)))
		}
		x, y := Key(a), Key(b)
		if ok(x) && ok(y) && x != y && x.String() == y.String() {
			t.Fatalf("%#x and %#x are both %q", a, b, x)
		}
	})
}

// Match is respected, InOrder keeps the order, and what the cursor is on when
// Update is called with the same items stays.
func FuzzModelPicker(f *testing.F) {
	f.Add("ab", 3, true, uint8(9))
	f.Fuzz(func(t *testing.T, pat string, mod int, order bool, n uint8) {
		mod = 1 + mod&15
		p := Picker{InOrder: order}
		p.Match = func(_, s string) (int, bool) { return int(s[0]) % 7, int(s[0])%mod != 0 }
		text := func(i int) string { return string([]byte{byte(i)}) }
		p.Update(int(n), text)
		p.Filter.Set(pat)
		s := NewScreen(20, 300)
		var got, want []int
		p.Draw(s.View(), func(_ View, i int) { got = append(got, i) })
		for i := 0; i < int(n); i++ {
			if _, ok := p.Match("", text(i)); ok || pat == "" {
				want = append(want, i)
			}
		}
		if !order && pat != "" {
			slices.SortStableFunc(want, func(a, b int) int { return b%7 - a%7 })
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		if out := strings.Split(s.String(), "\n"); pat != "" && !strings.HasPrefix(out[1], fmt.Sprintf("%d of %d items", len(want), n)) {
			t.Fatalf("status %q", out[1])
		}
	})
}
