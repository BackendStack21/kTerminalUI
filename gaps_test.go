//go:build linux || darwin

package ktui

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

// TestDecodeMore continues the table in input_test.go.
func TestDecodeMore(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[7~\x1b[8~\x1b[12~\x1b[13~\x1b[14~\x1b[18~\x1b[19~\x1b[20~": "home end f2 f3 f4 f7 f8 f9",
		"\x1b[[B\x1b[[C\x1b[[D\x1bOQ\x1bOR":                              "f2 f3 f4 f2 f3",
		"\x1bOj\x1bOk\x1bOy":                                             "* + 9",
		"\x1b[1;3A\x1b[1;2P\x1b[1;6D":                                    "alt+up shift+f1 ctrl+shift+left",
		"\x1b[9u\x1b[8u\x1b[127u\x1b[32;5u\x1b[127;5u":                   "tab backspace backspace ctrl+space ctrl+backspace",
		"\x1b[57408u\x1b[57409u\x1b[57413u\x1b[57414u\x1b[57416u":        "9 . + enter ,",
		"\x1b[57417u\x1b[57420u\x1b[57423u\x1b[57426u\x1b[57427u":        "left down home delete",
		"\x1b[1114111u\x1b[1114112u\x1b[128u\x1b[55296u\x1b[63743u":      "\U0010ffff",
		"\x1b[97;17u\x1b[97;33u\x1b[97;1u":                               "a", // Hyper and Meta are ignored
		"\x1b[<1;2;1M\x1b[<4;1;1M\x1b[<8;1;1M\x1b[<16;1;1M":              "mouse-middle@1,0 shift+mouse-left@0,0 alt+mouse-left@0,0 ctrl+mouse-left@0,0",
		"\x1b[<65;1;1M\x1b[<66;1;1M\x1b[<67;1;1M":                        "wheel-down@0,0 wheel-left@0,0 wheel-right@0,0",
		"\x1b[<128;1;1M\x1b[<0;0;1M\x1b[<0;1;0M":                         "",
		"\x1b[1;2;3;4;5;6;7x\x1b[1;5;1;1;1A\x1b[97:65:1:1:1u":            "ctrl+up a", // more parameters than there is room for
		"\x1b[1 qa\x1b[99@b\x1b[1 A":                                     "a b up",
		"\x1b[122;2u\x1b[90;5u\x1b[65;5u\x1b[126u\x1b[160u":              "Z ctrl+z ctrl+a ~ \u00a0",
		"\x1b[97::113;5u\x1b[65;2u":                                      "ctrl+a A", // on a French keyboard, where A is in the place of Q
		"\x1b[57398u\x1b[63744u":                                         "\uf900",
		"\x1c\x1d\x1a\x01":                                               "ctrl+\\ ctrl+] ctrl+z ctrl+a",
		"\u0080\u009f\u00a0~":                                            "\u00a0 ~",
	} {
		d := &decoder{}
		d.feed([]byte(in))
		if got := decode(d, true); got != want {
			t.Errorf("%q: got %s, want %s", in, got, want)
		}
	}
	big := strings.Repeat("x", 1<<17)
	d := &decoder{}
	d.feed([]byte("\x1b[200~" + big + pasteEnd + "yz"))
	if got := decode(d, false); got != fmt.Sprintf("paste(%q) y z", big) {
		t.Error("lost what follows a long paste:", got[len(got)-9:])
	}
	d = &decoder{}
	for i := 0; i < 5000; i++ {
		d.feed([]byte("abc"))
		decode(d, false)
	}
	if cap(d.buf) > 1000 {
		t.Error("input is never forgotten, buffer has", cap(d.buf))
	}
	d = &decoder{} // must not wait for the end of garbage forever
	d.feed([]byte("\x1b[" + strings.Repeat("1", 300)))
	if decode(d, false); d.partial() {
		t.Error("still waiting for the end of a sequence of 300 bytes")
	}
	if (Ctrl|'a').Rune() != 0 || KeyEsc.Rune() != 0 || Key(' ').Rune() != ' ' {
		t.Error("Rune")
	}
}

// marked puts | at the cursor and [ at the other end of the selection.
func marked(text string, pos, anchor int) string {
	if anchor < 0 || anchor == pos {
		return text[:pos] + "|" + text[pos:]
	} else if anchor < pos {
		return text[:anchor] + "[" + text[anchor:pos] + "|" + text[pos:]
	}
	return text[:pos] + "|" + text[pos:anchor] + "[" + text[anchor:]
}

func unmark(s string) (text string, pos, anchor int) {
	text = strings.NewReplacer("|", "", "[", "").Replace(s)
	pos = strings.Index(strings.Replace(s, "[", "", 1), "|")
	return text, pos, strings.Index(strings.Replace(s, "|", "", 1), "[")
}

func TestEditingKeys(t *testing.T) {
	const five = "a\nb\nc\nd\ne"
	for _, tc := range []struct {
		from string
		keys []Key // each of which does the same
		want string
	}{
		{"one two|", []Key{KeyLeft, Ctrl | 'b'}, "one tw|o"},
		{"one\n|", []Key{Ctrl | 't'}, "one\n|"},
		{"one\n|\ntwo", []Key{Ctrl | 't'}, "one\n|\ntwo"},
		{"a|", []Key{Ctrl | 't'}, "a|"},
		{"on|e", []Key{KeyRight, Ctrl | 'f'}, "one|"},
		{"one two|", []Key{Ctrl | KeyLeft, Alt | KeyLeft, Alt | 'b'}, "one |two"},
		{"|one two", []Key{Ctrl | KeyRight, Alt | KeyRight, Alt | 'f'}, "one| two"},
		{"x\non|e\ny", []Key{KeyHome, Ctrl | 'a'}, "x\n|one\ny"},
		{"x\no|ne\ny", []Key{KeyEnd, Ctrl | 'e'}, "x\none|\ny"},
		{"x\no|ne\ny", []Key{Ctrl | KeyHome, Alt | '<'}, "|x\none\ny"},
		{"x\no|ne\ny", []Key{Ctrl | KeyEnd, Alt | '>'}, "x\none\ny|"},
		{"on|e", []Key{KeyBackspace, Shift | KeyBackspace}, "o|e"},
		{"o|ne", []Key{KeyDelete, Ctrl | 'd'}, "o|e"},
		{"one two|", []Key{Ctrl | 'w', Alt | KeyBackspace, Ctrl | KeyBackspace}, "one |"},
		{"|one two", []Key{Alt | 'd', Ctrl | KeyDelete, Alt | KeyDelete}, "| two"},
		{"one\nt|wo", []Key{Ctrl | 'u'}, "one\n|wo"},
		{"one\n|two", []Key{Ctrl | 'u', KeyBackspace}, "one|two"},
		{"o|ne\ntwo", []Key{Ctrl | 'k'}, "o|\ntwo"},
		{"one|\ntwo", []Key{Ctrl | 'k', KeyDelete}, "one|two"},
		{"ab|c", []Key{Ctrl | 't'}, "acb|"},
		{"abc|\nd", []Key{Ctrl | 't'}, "acb|\nd"},
		{"|abc", []Key{Ctrl | 't'}, "|abc"},
		{"a\n|bc", []Key{Ctrl | 't'}, "a\n|bc"},
		{"o|ne two", []Key{Alt | 'u'}, "oNE| two"},
		{"|ONE TWO", []Key{Alt | 'l'}, "one| TWO"},
		{"one| tWO", []Key{Alt | 'c'}, "one Two|"},
		{"one| .", []Key{Alt | 'c'}, "one .|"},
		{"one|", []Key{Shift | KeyLeft, Ctrl | Shift | 'b'}, "on|e["},
		{"on|e[", []Key{KeyLeft}, "on|e"},
		{"o|ne[", []Key{KeyRight}, "one|"},
		{"o[n|e", []Key{KeyRight}, "on|e"},
		{"one 12x|", []Key{Ctrl | 'w'}, "one |"},
		{"o[ne|", []Key{KeyLeft}, "o|ne"},
		{"on|e[", []Key{Shift | KeyHome}, "|one["},
		{"on|e[", []Key{KeyHome}, "|one"},
		{"on|e[", []Key{'X'}, "onX|"},
		{"o[n|e", []Key{KeyDelete, KeyBackspace, Ctrl | 'k', Ctrl | 'u', Ctrl | 'w'}, "o|e"},
		{"o|ne", []Key{Ctrl | 'g'}, "[one|"},
		{"one|", []Key{KeyEnter}, "one\n|"},
		{"abcd\nxyz\nefg|h", []Key{KeyUp, Ctrl | 'p'}, "abcd\nxyz|\nefgh"},
		{"ab|cd\nxyz", []Key{KeyDown, Ctrl | 'n'}, "abcd\nxy|z"},
		{"ab|c\nd", []Key{KeyUp, KeyPgUp}, "|abc\nd"},
		{"a\nb|cd", []Key{KeyDown, KeyPgDn}, "a\nbcd|"},
		{"ab\nxy|", []Key{Shift | KeyUp}, "ab|\nxy["},
		{strings.Replace(five, "e", "|e", 1), []Key{KeyPgUp}, strings.Replace(five, "c", "|c", 1)},
		{strings.Replace(five, "b", "|b", 1), []Key{KeyPgDn}, strings.Replace(five, "d", "|d", 1)},
	} {
		for _, k := range tc.keys {
			var ta TextArea
			ta.view = NewScreen(20, 3).View()
			text, pos, anchor := unmark(tc.from)
			if ta.Text, ta.Pos = text, pos; anchor >= 0 {
				ta.Select(anchor, pos)
			}
			used := ta.Handle(key(k))
			if got := marked(ta.Text, ta.Pos, ta.anchor-1); got != tc.want || !used {
				t.Errorf("%q, %v: got %q, want %q", tc.from, k, got, tc.want)
			}
		}
	}
	// A password field does not tell where words begin.
	for k, want := range map[Key]string{
		Alt | 'b': "|one two x", Ctrl | KeyLeft: "|one two x", Alt | KeyLeft: "|one two x",
		Alt | 'f': "one two x|", Ctrl | KeyRight: "one two x|", Alt | KeyRight: "one two x|",
		Ctrl | 'w': "|wo x", Alt | KeyBackspace: "|wo x", Ctrl | KeyBackspace: "|wo x",
		Alt | 'd': "one t|", Alt | KeyDelete: "one t|", Ctrl | KeyDelete: "one t|",
		Alt | 'u': "one t|wo x", Alt | 'l': "one t|wo x", Alt | 'c': "one t|wo x", 'X': "one tX|wo x",
	} {
		in := Input{Text: "one two x", Pos: 5, Mask: '*'}
		if used := in.Handle(key(k)); marked(in.Text, in.Pos, -1) != want || !used {
			t.Errorf("masked, %v: got %q, want %q", k, marked(in.Text, in.Pos, -1), want)
		}
	}
}

func TestInputMouseAndSuggestions(t *testing.T) {
	s := NewScreen(5, 1)
	for _, mask := range []rune{0, '*'} { // clicks count from what is scrolled out
		in := Input{Text: "abcdefghij", Pos: 10, Mask: mask}
		in.Draw(s.View(), true)
		if in.Handle(Event{Kind: EventMouse, Key: MouseLeft, X: 1}); in.Pos != 7 || s.curX != 4 {
			t.Errorf("mask %q: clicked at %d, cursor in column %d", mask, in.Pos, s.curX)
		}
		if in.Handle(Event{Kind: EventMouse, Key: MouseLeft, X: 1, Y: 1}) || in.Handle(Event{Kind: EventMouse, Key: MouseRight}) {
			t.Error("used a mouse event that is not for it")
		}
	}
	(&Input{Text: "abc", Mask: -1, view: s.View()}).Handle(Event{Kind: EventMouse, Key: MouseLeft, X: 2})
	if in := (Input{Text: "a", Pos: 1, Mask: '*', Suggest: []string{"abc"}}); in.Suggestion() != "" {
		t.Error("a password is suggested")
	}
	long := Input{Text: "abcdefghij", Pos: 10}
	long.Draw(s.View(), true)
	long.Text, long.Pos = "abcdefg", 5
	s.Clear()
	long.Draw(s.View(), true)
	snapshot(t, s, "defg") // as much as fits, with room for the cursor at the end
	in := Input{Suggest: []string{"ape", "apple", "apricot"}}
	for _, step := range []struct {
		k    Key
		want string // on offer afterwards
	}{{'a', "ape"}, {KeyUp, "apricot"}, {KeyUp, "apple"}, {KeyDown, "apricot"}, {KeyDown, "ape"}, {KeyDown, "apple"},
		{'p', "ape"}, {KeyLeft, ""}, {KeyEnd, "ape"}, {KeyRight, ""}} {
		if press1(in.Handle, step.k); in.Suggestion() != step.want {
			t.Errorf("after %v: %q is suggested, want %q", step.k, in.Suggestion(), step.want)
		}
	}
	if in.Text != "ape" || in.Pos != 3 {
		t.Errorf("Right accepted %q", in.Text)
	}
	in = Input{Hint: "name"}
	s.Clear()
	in.Draw(s.View(), false)
	if snapshot(t, s, "name"); s.curY >= 0 || s.back[0].Attr != Dim {
		t.Error("hint is not dim, or there is a cursor without focus")
	}
}

func TestTextAreaMouse(t *testing.T) {
	s := NewScreen(11, 3) // wraps at 10
	ta := TextArea{Text: "0123456789abcd\n1\n2\n3\n4\n5"}
	ta.Draw(s.View(), true)
	mouse := func(k Key, x, y int, used bool, want int) {
		t.Helper()
		if got := ta.Handle(Event{Kind: EventMouse, Key: k, X: x, Y: y}); got != used || ta.Pos != want {
			t.Errorf("%v at %d,%d: used %v, at %d, want %d", k, x, y, got, ta.Pos, want)
		}
	}
	mouse(MouseLeft, 10, 0, true, 9) // the end of a wrapped line is not the next line
	mouse(MouseLeft, 1, 1, true, 11)
	mouse(Shift|MouseLeft, 3, 1, true, 13)
	if ta.Selected() != "bc" {
		t.Errorf("selected %q", ta.Selected())
	}
	mouse(MouseRelease, 3, 1, true, 13)
	mouse(MouseDrag, 0, 0, false, 13)
	mouse(WheelDown, 0, 0, true, 20) // in column 3, which is past the end
	mouse(WheelUp, 0, 0, true, 13)
	mouse(WheelDown, 0, 3, false, 13)
	mouse(MouseLeft, 0, 0, true, 0)
	mouse(MouseDrag, 0, 50, true, 17) // dragging below the last row goes one line on
	mouse(MouseRight, 0, 0, false, 17)
	ta.top = 3
	mouse(MouseDrag, 0, -50, true, 15)
	ta = TextArea{Hint: "write", Style: Style{Bg: Blue}}
	s.Clear()
	ta.Draw(s.View(), false)
	if snapshot(t, s, "write"); s.back[0].Attr != Dim || s.back[32].Bg != Blue || s.curY >= 0 {
		t.Error("hint or style")
	}
	ta.Text = "0123456789abcd\n1\n2\n3\n4\n5"
	ta.Draw(s.View(), false)
	if lines := ta.Lines(8); lines != 7 {
		t.Error("lines:", lines)
	}
}

func TestScrollingKeys(t *testing.T) {
	line := strings.Repeat("0123456789", 4)
	text := line + strings.Repeat("\n"+line, 19)
	s := NewScreen(10, 5)
	for _, tc := range []struct {
		keys      []Key
		top, left int // of a Viewport that was at 10, 12
		cursor    int // of a List that was at 10, -1 if it does not use the key
		page      int // of a Pager that was on 2 of 5
	}{
		{[]Key{KeyUp}, 9, 12, 9, 2},
		{[]Key{KeyDown}, 11, 12, 11, 2},
		{[]Key{WheelUp}, 7, 12, 7, 2},
		{[]Key{WheelDown}, 13, 12, 13, 2},
		{[]Key{KeyPgUp}, 6, 12, 6, 1},
		{[]Key{KeyPgDn}, 14, 12, 14, 3},
		{[]Key{' '}, 14, 12, -1, 2},
		{[]Key{Ctrl | 'u'}, 8, 12, -1, 2},
		{[]Key{Ctrl | 'd'}, 12, 12, -1, 2},
		{[]Key{KeyLeft}, 10, 6, -1, 1},
		{[]Key{KeyRight}, 10, 18, -1, 3},
		{[]Key{WheelLeft, Shift | WheelUp}, 10, 6, -1, 2},
		{[]Key{WheelRight, Shift | WheelDown}, 10, 18, -1, 2},
		{[]Key{KeyHome}, 0, 12, 0, 0},
		{[]Key{KeyEnd}, 15, 12, 19, 4},
		{[]Key{KeyEsc, KeyEnter}, 10, 12, -1, 2},
	} {
		for _, k := range tc.keys {
			ev := key(k)
			if k&^mods >= MouseLeft {
				ev.Kind = EventMouse
			}
			p, l, pg := Viewport{Top: 10, Left: 12}, List{Cursor: 10}, Pager{Page: 2}
			p.Draw(s.View(), text)
			if used := p.Handle(ev); p.Top != tc.top || p.Left != tc.left || used != (k != KeyEsc && k != KeyEnter) {
				t.Errorf("viewport, %v: at %d, %d, want %d, %d", k, p.Top, p.Left, tc.top, tc.left)
			}
			l.Draw(s.View(), 20, func(View, int) {})
			if used := l.Handle(ev); used != (tc.cursor >= 0) || used && l.Cursor != tc.cursor {
				t.Errorf("list, %v: at %d, want %d", k, l.Cursor, tc.cursor)
			}
			pg.Bounds(50)
			if used := pg.Handle(ev); pg.Page != tc.page || used != (tc.page != 2) {
				t.Errorf("pager, %v: on %d, want %d", k, pg.Page, tc.page)
			}
			if ev.X = 10; ev.Kind == EventMouse && (p.Handle(ev) || l.Handle(ev)) {
				t.Errorf("used %v outside of the view", k)
			}
		}
	}
	p := Viewport{Top: 5}
	p.Draw(s.View(), text)
	if p.Percent() != 33 || p.AtEnd() {
		t.Error("at", p.Percent())
	}
	for i := 0; i < 9; i++ {
		press1(p.Handle, KeyRight)
	}
	if p.Left != 30 {
		t.Error("scrolled right to", p.Left)
	}
	p.Draw(s.View(), "short\n"+line[:25])
	if p.Left != 15 {
		t.Error("the text is out of sight, scrolled right to", p.Left)
	}
	for _, k := range []Key{KeyPgDn, Ctrl | 'd'} { // move by a line at least
		row := s.View().Sub(0, 0, 10, 1)
		p, l := Viewport{}, List{Height: 9}
		p.Draw(row, text)
		l.Draw(row, 20, func(v View, _ int) { v.Print(0, 0, Style{}, "row") })
		p.Handle(key(k))
		if l.Handle(key(KeyPgDn)); p.Top != 1 || l.Cursor != 1 {
			t.Errorf("%v in one line goes to %d and %d", k, p.Top, l.Cursor)
		}
	}
	pg := Pager{Page: 4}
	pg.Bounds(50)
	if press1(pg.Handle, KeyRight); pg.Page != 4 {
		t.Error("beyond the last page")
	}
	if pg.Page = 0; !pg.Handle(key(KeyLeft)) || pg.Page != 0 {
		t.Error("before the first page")
	}
	if Vi(key('x')) != key('x') {
		t.Error("Vi changed x")
	}
	for from, to := range map[Key]Key{'h': KeyLeft, 'j': KeyDown, 'k': KeyUp, 'l': KeyRight,
		'g': KeyHome, 'G': KeyEnd, Ctrl | 'b': KeyPgUp, Ctrl | 'f': KeyPgDn} {
		if got := Vi(key(from)).Key; got != to {
			t.Errorf("Vi turns %v into %v", from, got)
		}
	}
}

func TestHighlightStyle(t *testing.T) {
	s := NewScreen(12, 2)
	p := Viewport{Mark: Style{Fg: Red}}
	p.Highlight([][]int{{1, 2}, {3, 4}, {8, 9}})
	p.Next(1)
	p.Draw(s.View(), "abcdef\nghi\njkl")
	got := ""
	for _, c := range s.back {
		got += map[Style]string{{}: ".", {Fg: Red}: "m", {Fg: Red, Attr: Bold | Underline}: "C"}[c.Style]
	}
	if want := ".m.C.........m.........."; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	p.Mark = Style{}
	if p.Draw(s.View(), "abcdef\nghi\njkl"); s.back[1].Attr != Reverse {
		t.Error("marks are not reversed by default")
	}
	p.Highlight([][]int{{0, 1}, {11, 12}})
	p.Next(-1)
	p.Draw(s.View(), "abcdef\nghi\njkl")
	if p.Top != 1 {
		t.Error("highlight in the last line is out of sight, top is", p.Top)
	}
}

func TestListGeometry(t *testing.T) {
	bar := func(top, visible, total int) string {
		s := NewScreen(1, 4)
		s.View().Scrollbar(top, visible, total)
		return strings.ReplaceAll(s.String(), "\n", "")
	}
	for _, tc := range []struct {
		top, visible, total int
		want                string
	}{
		{0, 4, 16, "┃│││"}, {6, 4, 16, "││┃│"}, {12, 4, 16, "│││┃"}, {99, 4, 16, "│││┃"}, {-9, 4, 16, "┃│││"},
		{0, 8, 16, "┃┃││"}, {0, 99, 100, "┃┃┃│"}, {1, 99, 100, "│┃┃┃"}, {0, 4, 4, "┃┃┃┃"}, {0, 0, 4, "┃┃┃┃"}, {0, 1, 1000, "┃│││"},
	} {
		if got := bar(tc.top, tc.visible, tc.total); got != tc.want {
			t.Errorf("scrollbar %d, %d, %d: got %s, want %s", tc.top, tc.visible, tc.total, got, tc.want)
		}
	}

	s := NewScreen(4, 5)
	l := List{Height: 2}
	draw := func(n int) {
		s.Clear()
		l.Draw(s.View(), n, func(v View, i int) { v.Print(0, 0, Style{}, fmt.Sprint(i)); v.Print(0, 1, Style{}, "-") })
	}
	click := func(y int) bool { return l.Handle(Event{Kind: EventMouse, Key: MouseLeft, Y: y}) }
	l.Cursor = 5
	draw(10)
	snapshot(t, s, "4  │\n-  │\n5  ┃\n-  │\n   │")
	if s.back[0].Attr != 0 || s.back[2*4].Attr != Reverse || s.back[3*4].Attr != Reverse {
		t.Error("the current row is not the one that is reversed")
	}
	if click(4) || l.Cursor != 5 || !click(1) || l.Cursor != 4 || !click(3) || l.Cursor != 5 {
		t.Error("clicked on", l.Cursor)
	}
	draw(1)
	if snapshot(t, s, "0\n-"); click(2) || !click(0) {
		t.Error("clicked below the last row")
	}

	s = NewScreen(11, 3)
	tb := Table{Cols: []Column{{Title: "A", Width: 3}, {Title: "B"}, {Title: "C", Right: true}}}
	tb.Draw(s.View(), 9, func(v View, _, col int) { v.Print(0, 0, Style{}, strings.Repeat(string(rune('a'+col)), 9)) })
	snapshot(t, s, "A   B    C\naaa bb ccc┃\naaa bb ccc│")
	s = NewScreen(10, 2)
	tb = Table{Cols: []Column{{Title: "A"}, {}, {}}} // eight columns for three
	tb.Draw(s.View(), 1, func(v View, _, col int) { v.Print(0, 0, Style{}, strings.Repeat(string(rune('a'+col)), 9)) })
	snapshot(t, s, "A\naa bbb ccc")
}

func TestPickerKeys(t *testing.T) {
	s := NewScreen(20, 5)
	p := Picker{Title: "Any"}
	items := []string{"b1", "a1", "b2", "a2", "b3", "a3", "b4", "a4"}
	p.Update(len(items), func(i int) string { return items[i] })
	p.Draw(s.View(), nil)
	snapshot(t, s, "Any\n8 items\nb1                 ┃\na1                 │\nb2                 │")
	step := func(k Key, index int, filter string) {
		t.Helper()
		if used := p.Handle(key(k)); !used || p.Index() != index || p.Filter.Text != filter {
			t.Errorf("%v: used %v, at %d, filter %q; want %d, %q", k, used, p.Index(), p.Filter.Text, index, filter)
		}
	}
	step(KeyDown, 1, "")
	step('/', 1, "")
	step(KeyDown, 2, "")
	step(KeyUp, 1, "")
	step(KeyPgDn, 3, "")
	step(KeyPgUp, 1, "")
	step(KeyDown, 2, "")
	step('a', 1, "a") // the best match comes first
	step(KeyEnter, 1, "a")
	step(KeyEnd, 7, "a")
	p.Draw(s.View(), nil)
	if a, b := s.back[2*20], s.back[2*20+1]; a.Attr&Underline == 0 || b.Attr&Underline != 0 {
		t.Error("matching characters are not underlined")
	}
	step(KeyEsc, 7, "")
	step('/', 7, "")
	step('b', 0, "b")
	items = append([]string{"new"}, items...)
	if p.Update(len(items), p.text); p.Index() != 1 {
		t.Error("filter is out of date, at", p.Index())
	}
	step(KeyEsc, 1, "")
	if p.Typing {
		t.Error("Esc does not end typing")
	}

	for _, tc := range []struct{ pattern, better, worse string }{
		{"foo", "foo a", "foo abc"}, {"abc", "xabxcx", "xaxbxc"}, {"abc", "a b xc", "axbxxc"}, {"fb", "fooBar", "foobar"}, {"bar", "fooBar", "foobar"}, {"ab", "zab", "a b"},
	} {
		x, _ := Fuzzy(tc.pattern, tc.better)
		if y, _ := Fuzzy(tc.pattern, tc.worse); x <= y {
			t.Errorf("%q: %q has %d, %q has %d", tc.pattern, tc.better, x, tc.worse, y)
		}
	}
	for text, want := range map[string]string{"xxAbc": "..mmm", "a-b-c": "m.m.m", "世a界bc": "..m..mm", "ab": ".."} {
		s := NewScreen(Width(text), 1)
		end, got := s.View().PrintMatch(0, 0, Style{}, Style{Attr: Bold}, text, "abc"), ""
		for _, c := range s.back {
			got += map[Attr]string{0: ".", Bold: "m"}[c.Attr]
		}
		if got != want || end != Width(text) || strings.TrimSpace(s.String()) != text {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}

func TestTreeKeys(t *testing.T) {
	s := NewScreen(16, 6)
	leaf := &Node{Text: "leaf"}
	kid := &Node{Text: "kid", Kids: []*Node{leaf}}
	root := &Node{Text: "root", Open: true, Kids: []*Node{kid, {Text: "last"}}}
	var tr Tree
	tr.Draw(s.View(), []*Node{root})
	step := func(ev Event, at string, open string) {
		t.Helper()
		used := tr.Handle(ev)
		if got := fmt.Sprint(root.Open, kid.Open, leaf.Open); !used || tr.Current().Text != at || got != open {
			t.Errorf("%v: at %s with %s, want %s with %s", ev.Key, tr.Current().Text, got, at, open)
		}
		tr.Draw(s.View(), []*Node{root})
	}
	click := func(y int) Event { return Event{Kind: EventMouse, Key: MouseLeft, Y: y} }
	step(key(KeyRight), "kid", "true false false")
	step(key(KeyRight), "kid", "true true false")
	step(key(KeyRight), "leaf", "true true false")
	step(key(KeyRight), "leaf", "true true false")
	step(key(' '), "leaf", "true true false")
	step(key(KeyLeft), "kid", "true true false")
	step(key(KeyLeft), "kid", "true false false")
	step(key(' '), "kid", "true true false")
	tr.Handle(key(KeyLeft))
	step(key(' '), "kid", "true true false")
	if press1(tr.Handle, KeyEnd); tr.Current().Text != "last" {
		t.Error("End goes to", tr.Current().Text)
	}
	step(click(1), "kid", "true true false")
	step(click(3), "last", "true true false")
	step(click(1), "kid", "true true false")
	step(click(1), "kid", "true false false")
	step(click(0), "root", "true false false")
	step(key(KeyLeft), "root", "false false false")
	step(key(KeyLeft), "root", "false false false")
	a := &Node{Text: "a", Open: true, Kids: []*Node{{Text: "b", Open: true, Kids: []*Node{{Text: "c"}}}}}
	tr = Tree{Row: func(v View, n *Node) { v.Print(0, 0, Style{}, n.Text) }}
	s.Clear()
	tr.Draw(s.View(), []*Node{a})
	snapshot(t, s, "▾ a\n╰ ▾ b\n  ╰   c")
	tr = Tree{List: List{Height: 2}}
	tr.Draw(s.View().Sub(0, 0, 16, 5), []*Node{{Text: "a"}, {Text: "b"}, {Text: "c"}})
	if tr.Handle(click(4)) || tr.Cursor != 0 {
		t.Error("a click below the last row that fits went to", tr.Cursor)
	}
}

func TestFilePickerMoves(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"x/1", "x/2", "x/3", "y/.dot", "y/4", "z"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, f), make([]byte, 1234), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.Symlink("x", filepath.Join(dir, "link"))
	f := FilePicker{Dir: filepath.Join(dir, "x")}
	at := func(want string) {
		t.Helper()
		if got, _ := filepath.Rel(dir, f.Path()); got != want {
			t.Errorf("at %s, want %s", got, want)
		}
	}
	press1(f.Handle, KeyEnd) // before the first Draw
	at("x/3")
	f.Dir = dir
	f.Handle(key(KeyEsc))
	at("x")
	f.Dir = filepath.Join(dir, "y") // by the program
	press1(f.Handle, KeyUp)
	at("y/4")
	f.Hidden = true
	press1(f.Handle, KeyHome)
	at("y/.dot")
	press1(f.Handle, KeyBackspace)
	at("y")
	press1(f.Handle, KeyDown)
	at("link")
	press1(f.Handle, KeyEnter) // follows it
	at("link/1")
	press1(f.Handle, KeyRight) // only Enter picks
	if press1(f.Handle, ' '); f.Picked != "" {
		t.Error("picked", f.Picked)
	}
	press1(f.Handle, KeyEnter)
	if f.Picked != filepath.Join(dir, "link/1") {
		t.Error("picked", f.Picked)
	}
	s := NewScreen(60, 5)
	f.Dir = dir
	f.Draw(s.View())
	rows := strings.Split(s.String(), "\n")
	date := time.Now().Format("2006-01")
	if !strings.Contains(rows[4], "1.2 kB") && !strings.Contains(rows[3], "B") || !strings.Contains(rows[1], date) || strings.Contains(rows[1], "B ") {
		t.Errorf("sizes and dates:\n%s", s)
	}
	f = FilePicker{Dir: dir}
	if f.Handle(key(' ')) || f.Picked != "" {
		t.Error("a directory was picked as a file")
	}
	os.Symlink("nowhere", filepath.Join(dir, "y", "dead"))
	f.Dir = filepath.Join(dir, "y")
	s.Clear()
	if f.Draw(s.View()); !strings.Contains(s.String(), "\ndead ") {
		t.Errorf("no dangling link in %q", s)
	}
	f = FilePicker{Dir: dir, Dirs: true}
	if press1(f.Handle, KeyEnd); f.Path() != filepath.Join(dir, "z") || f.Handle(key(' ')) || f.Picked != "" {
		t.Error("a file was picked as a directory")
	}
	f.Dir = filepath.Join(dir, "gone")
	s.Clear()
	if f.Draw(s.View()); !strings.Contains(strings.ReplaceAll(s.String(), "\n", " "), "no such file") {
		t.Errorf("error is not shown: %q", s)
	}
	if got := byteSize(1000) + byteSize(9940) + byteSize(9960); got != "1.0 kB9.9 kB10 kB" {
		t.Error(got)
	}
	f = FilePicker{}
	wd, _ := os.Getwd()
	if press1(f.Handle, KeyLeft); f.Dir != filepath.Dir(wd) || f.Path() != wd {
		t.Error("from the current directory Left goes to", f.Dir, f.Path())
	}
}

func TestChartsMore(t *testing.T) {
	line := func(w int, draw func(v View)) string {
		s := NewScreen(w, 1)
		draw(s.View())
		return strings.TrimSuffix(s.String(), "\n")
	}
	for fraction, want := range map[float64]string{-1: "", 0: "", 0.5: "██", 0.03: "▏", 0.97: "███▉", 1: "████", 9: "████", math.Inf(1): "████", math.NaN(): ""} {
		if got := line(4, func(v View) { v.Gauge(Style{}, fraction) }); got != want {
			t.Errorf("Gauge(%v) is %q, want %q", fraction, got, want)
		}
	}
	if got := line(5, func(v View) { v.Spark(Style{}, []float64{9, 1, 2, 4, 8, -1}, 4) }); got != "▂▄██" {
		t.Errorf("Spark is %q", got)
	}
	if got := line(3, func(v View) { v.Spark(Style{}, []float64{0, -1, 0}, 0) }); got != "" {
		t.Errorf("Spark without data is %q", got)
	}
	for fraction, want := range map[float64]string{-1: "       0%", 0.5: "██    50%", 2: "████ 100%"} {
		var p Progress
		if got := line(9, func(v View) { p.Draw(v, fraction) }); got != want {
			t.Errorf("Progress of %v is %q, want %q", fraction, got, want)
		}
	}
	s := NewScreen(5, 1)
	p := Progress{From: RGB(0x102030), To: RGB(0xf0e0d0), NoPercent: true, Track: Style{Bg: Blue}}
	p.Draw(s.View(), 1)
	if a, b, c := s.back[0], s.back[2], s.back[4]; a.Fg != p.From || b.Fg != RGB(0x808080) || c.Fg != p.To || c.Bg != Blue {
		t.Errorf("gradient from %x over %x to %x", a.Fg, b.Fg, c.Fg)
	}
	p = Progress{Smooth: true}
	p.Draw(s.View(), 0)
	time.Sleep(20 * time.Millisecond)
	if p.Draw(s.View(), 1); p.shown <= 0 || p.shown >= 1 {
		t.Error("does not glide but shows", p.shown)
	}
	if Blend(RGB(0x102030), RGB(0), -1) != RGB(0x102030) || Blend(RGB(0), RGB(0x102030), 9) != RGB(0x102030) {
		t.Error("Blend is not limited")
	}
	x := Spinner{Frames: []string{"a", "b", "c"}, Every: time.Second}
	if got := x.Frame(time.Unix(3, 0)) + x.Frame(time.Unix(4, 0)) + x.Frame(time.Unix(5, 999)); got != "abc" {
		t.Error("spinner:", got)
	}

	var w Stopwatch
	w.before = time.Hour
	w.Start()
	if w.Start(); w.Elapsed() < time.Hour || w.Elapsed() > time.Hour+time.Minute {
		t.Error("earlier time is lost:", w.Elapsed())
	}
	w.Stop()
	if w.Reset(); w.Elapsed() != 0 || w.Running() {
		t.Error("Reset started it")
	}
	w.since = time.Now().Add(-time.Hour)
	if w.Reset(); w.Elapsed() > time.Minute || !w.Running() {
		t.Error("Reset while running:", w.Elapsed())
	}
}

func TestHelpMore(t *testing.T) {
	arrows := Bind("move", KeyUp, KeyDown, KeyLeft, KeyRight, KeyPgUp)
	off := Binding{Help: "a disabled one", Keys: []Key{'x'}, Disabled: true}
	for _, tc := range []struct {
		w      int
		full   bool
		groups [][]Binding
		want   string
	}{
		{26, false, [][]Binding{{arrows}}, "↑/↓/←/→/pgup move"},
		{17, false, [][]Binding{{arrows}}, "↑/↓/←/→/pgup move"},
		{16, false, [][]Binding{{arrows}}, " …"},
		{20, false, [][]Binding{{off, {Label: "?", Help: "help"}, off}, {Bind("quit", 'q')}}, "? help • q quit"},
		{15, false, [][]Binding{{Bind("help", '?')}, {Bind("quit", 'q')}}, "? help • q quit"},
		{14, false, [][]Binding{{Bind("help", '?')}, {Bind("quit", 'q')}}, "? help …"},
		{15, true, [][]Binding{{off}, {off, Bind("help", '?')}, {Bind("quit", 'q')}}, "? help   q quit"},
		{14, true, [][]Binding{{Bind("help", '?')}, {Bind("quit", 'q')}}, "? help"},
		{4, true, [][]Binding{{Bind("help", '?')}}, "? he"},
	} {
		s := NewScreen(tc.w, 2)
		Help{Full: tc.full}.Draw(s.View(), tc.groups...)
		if got := strings.TrimRight(s.String(), "\n"); got != tc.want {
			t.Errorf("width %d, full %v: got %q, want %q", tc.w, tc.full, got, tc.want)
		}
	}
}

func TestHelpStyle(t *testing.T) {
	s := NewScreen(8, 1)
	Help{}.Draw(s.View(), []Binding{Bind("a", 'x')})
	Help{Key: Style{Fg: Red}, Text: Style{Fg: Blue}}.Draw(s.View().Sub(4, 0, 4, 1), []Binding{Bind("a", 'x')})
	if s.back[0].Attr != Bold || s.back[2].Attr != Dim || s.back[4].Style != (Style{Fg: Red}) || s.back[6].Style != (Style{Fg: Blue}) {
		t.Errorf("%+v", s.back)
	}
}

func TestViewEdges(t *testing.T) {
	s := NewScreen(6, 3)
	v := s.View()
	for i, cut := range []func(int) View{v.CutTop, v.CutBottom, v.CutLeft, v.CutRight} {
		if c := cut(-2); c.W*c.H != 0 || v != s.View() {
			t.Errorf("cut %d of -2 rows or columns leaves %+v", i, v)
		}
	}
	v.Cursor(2, 1)
	v.Cursor(2, 3)
	v.Cursor(6, 1)
	if s.curX != 2 || s.curY != 1 {
		t.Error("cursor was moved out of the view to", s.curX, s.curY)
	}
	v.Print(0, 0, Style{}, "ae\u0301b") // the mark belongs to the e
	v.Print(-3, 1, Style{}, "世世\txy")
	v.Print(5, 1, Style{}, "世")
	v.Set(1, 2, Style{}, '世')
	v.Set(2, 2, Style{}, 'x')
	if want := "ae\u0301b\n\n  x\n"; s.String() != want || s.back[1].r != clusterLo {
		t.Errorf("got %q, want %q", s.String(), want)
	}
	v.Print(0, 0, Style{Fg: Red, Attr: Underline | Bold}, " ")
	v.Print(1, 0, Style{Fg: Red, Attr: Bold}, " ")
	if s.back[0].Attr != Underline|Bold || s.back[0].Fg != Red || s.back[1] != (cell{}) {
		t.Errorf("underlined blanks: %+v", s.back[:2])
	}
	if v.Sub(-1, -1, 3, 2) != v.Sub(0, 0, 2, 1) || v.Sub(1, 1, 4, 2).Sub(2, 1, 9, 9) != v.Sub(3, 2, 2, 1) || v.Inset(2, 1) != v.Sub(2, 1, 2, 1) ||
		v.Inset(1, 0) != v.Sub(1, 0, 4, 3) || v.Row(0, 0) != v || v.Col(0, 0) != v {
		t.Error("Sub, Inset, Row or Col")
	}
	v.Set(0, 0, Style{}, 0x7f)
	if s.back[0].r != utf8.RuneError {
		t.Errorf("Set lets %U through", s.back[0].r)
	}
	v.Print(0, 0, Style{}, "世世世")
	v.Print(1, 0, Style{}, "\t") // cuts two characters in half
	checkBuffer(t, s)
	if v.Print(0, 0, Style{}, "abcdef"); v.PrintFit(6, 0, Style{}, "zz") != 6 || !strings.HasPrefix(s.String(), "abcdef\n") {
		t.Errorf("PrintFit out of sight changed %q", s)
	}
	for _, a := range []Attr{Reverse, Strike} {
		if blank(Style{Attr: a, Fg: Red}) != (cell{0, Style{Attr: a, Fg: Red}}) {
			t.Error("blank loses attribute", a)
		}
	}
	s.Resize(8, 2)
	s.View().Box(Square, Style{}, "a")
	snapshot(t, s, "┌─ a ──┐\n└──────┘")
	if s.Resize(3, -1); s.H != 0 {
		t.Error("height", s.H)
	}
	s.Resize(2, 2)
	s.Resize(-1, 5)
	if s.Render(nil); s.W != 0 || s.H != 5 || s.String() != "\n\n\n\n\n" {
		t.Error("negative size")
	}
	s.Resize(8, 1)
	s.View().PrintRight(0, Style{}, "end")
	s.View().PrintCenter(0, Style{}, "ab")
	snapshot(t, s, "   abend")
	if n := s.View().Text(Style{}, "a\nb\nc", 1); n != 3 || !strings.HasPrefix(s.String(), "b") {
		t.Errorf("%d lines, shows %q", n, s)
	}
}

func TestStyleSequences(t *testing.T) {
	for _, tc := range []struct {
		depth    Colors
		from, to Style
		want     string
	}{
		{TrueColor, Style{}, Style{Bg: RGB(0x010203)}, "48;2;1;2;3"},
		{TrueColor, Style{}, Style{Bg: Index(16)}, "48;5;16"},
		{TrueColor, Style{}, Style{Fg: White, Bg: Gray}, "37;100"},
		{TrueColor, Style{Fg: Red, Bg: Red, Attr: Bold}, Style{Attr: Bold | Dim}, "2;39;49"},
		{TrueColor, Style{}, Style{Attr: allAttrs}, "1;2;3;4;5;7;9"},
		{TrueColor, Style{Fg: Red, Attr: Bold | Dim}, Style{Fg: Red, Attr: Bold}, "0;1;31"},
		{NoColor, Style{Fg: Red}, Style{Fg: Blue, Attr: Bold}, "1"},
		{Colors256, Style{}, Style{Fg: RGB(0x303030)}, "38;5;236"},
		{Colors256, Style{}, Style{Fg: RGB(0x5f87af)}, "38;5;67"},
		{Colors256, Style{}, Style{Fg: RGB(0x2f0000)}, "38;5;233"},
		{Colors256, Style{}, Style{Fg: RGB(0x00ff73)}, "38;5;48"},
		{Colors16, Style{}, Style{Fg: Index(196)}, "91"},
		{Colors16, Style{}, Style{Fg: Index(28)}, "32"},
		{Colors16, Style{}, Style{Fg: Index(18)}, "34"},
		{Colors16, Style{}, Style{Fg: Index(231)}, "97"},
		{Colors16, Style{}, Style{Fg: Index(16)}, "30"},
		{Colors16, Style{}, Style{Fg: Index(232)}, "30"},
		{Colors16, Style{}, Style{Fg: Index(240)}, "90"},
		{Colors16, Style{}, Style{Fg: Index(250)}, "37"},
		{Colors16, Style{}, Style{Fg: Index(15), Bg: Index(8)}, "97;100"},
		{Colors16, Style{}, Style{Fg: RGB(0xc0c000)}, "33"},
	} {
		s := Screen{Colors: tc.depth, style: tc.from}
		if got := string(s.pen(nil, tc.to)); got != "\x1b["+tc.want+"m" {
			t.Errorf("%v, %+v to %+v: got %q, want %s", tc.depth, tc.from, tc.to, got, tc.want)
		}
	}
}

func TestCopyAndDescriptors(t *testing.T) {
	p := newPTY(t)
	free := func() int { // the lowest unused descriptor
		fd, err := syscall.Dup(p.spare)
		if err != nil {
			t.Fatal(err)
		}
		syscall.Close(fd)
		return fd
	}
	term := p.open(Options{})
	if err := term.Copy("hi 世"); err != nil {
		t.Error(err)
	}
	p.expect("\x1b]52;c;aGkg5LiW\a")
	for i, before := 0, free(); i < 5; i++ {
		fd, _ := syscall.Dup(p.spare)
		term, err := open(fd, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if term.Close(); free() != before {
			t.Fatal("Close leaks descriptors")
		}
	}
}

func TestTermMore(t *testing.T) {
	p := newPTY(t)
	p.resize(0, 0) // like a serial line
	term := p.open(Options{})
	if term.W != 80 || term.H != 24 {
		t.Errorf("terminal of unknown size is %dx%d", term.W, term.H)
	}
	if raw := p.termios(); raw.Iflag&(syscall.ICRNL|syscall.IXON) != 0 || raw.Lflag&syscall.IEXTEN != 0 || raw.Cflag&syscall.CSIZE != syscall.CS8 {
		t.Errorf("terminal is not raw: %+v", raw)
	}
	start := time.Now()
	p.typed("\x1b")
	if ev := poll(t, term); ev.Key != KeyEsc || time.Since(start) > time.Second {
		t.Errorf("got %v after %v", ev.Key, time.Since(start))
	}
	send := func(after time.Duration, sig syscall.Signal) string { // while another program has the terminal
		term.Pause(func() {
			time.Sleep(after)
			syscall.Kill(os.Getpid(), sig)
			time.Sleep(20 * time.Millisecond)
		})
		return collect(term)
	}
	if got := send(pauseEnd+20*time.Millisecond, syscall.SIGINT); got != "" {
		t.Errorf("a late Ctrl+C for another program became %q", got)
	}
	if got := send(0, syscall.SIGTERM); got != "quit" {
		t.Errorf("SIGTERM during Pause became %q", got)
	}
}

// TestSuspend needs a session of its own, since the whole process group is
// stopped, unless as here there is no shell to continue it.
func TestSuspend(t *testing.T) {
	if os.Getenv("KTUI_SUSPEND") != "" {
		term, err := Open(Options{Mouse: true})
		if err != nil {
			os.Exit(1)
		}
		term.Run(func(v View) { v.Print(0, 0, Style{}, "child is up") }, func(ev Event) bool {
			if ev.Key == Ctrl|'z' {
				if err := term.Suspend(); err != nil {
					os.Exit(2)
				}
				term.Post("back")
			}
			return ev.Key != 'q'
		})
		os.Exit(42)
	}
	p := newPTY(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestSuspend$")
	cmd.Env = append(os.Environ(), "KTUI_SUSPEND=1")
	tty := os.NewFile(uintptr(p.slave), "tty")
	defer tty.Close()
	cmd.ExtraFiles = []*os.File{tty}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(5*time.Second, func() { cmd.Process.Kill() })
	defer timer.Stop()
	p.expect("child is up")
	p.typed("\x1a")
	p.expect(mouseOff + leaveSeq + enterSeq + mouseOn)
	p.typed("q")
	if cmd.Wait(); cmd.ProcessState.ExitCode() != 42 {
		t.Error("child:", cmd.ProcessState)
	}
}

func TestWidthMore(t *testing.T) {
	i := 0 // the shortcuts of RuneWidth must agree with the table
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if i < len(wideRunes) && r > wideRunes[i][1] {
			i++
		}
		if w, wide := RuneWidth(r), i < len(wideRunes) && r >= wideRunes[i][0]; w != 0 && w == 2 != wide {
			t.Fatalf("%U has width %d", r, w)
		}
	}
	for r, want := range map[rune]int{0x2ff: 1, 0x300: 0, 0x488: 0, 0xad: 1, 0x600: 1, 0x115f: 2, 0x1160: 0, 0x11ff: 0, 0x1200: 1, 0x2027: 1,
		0x2028: 0, 0x2029: 0, 0x202e: 0, 0x2060: 0, 0x2065: 0, 0xd7b0: 0, 0xd7fb: 0, 0xfeff: 0, 0xe0000: 0, 0xe0fff: 0, 0xe1000: 1} {
		if got := RuneWidth(r); got != want {
			t.Errorf("%U has width %d, want %d", r, got, want)
		}
	}
	for s, want := range map[string]int{"a\u200d👩": 3, "☝\u200d👍": 2, "☝\u200d🏽": 2, "a🏽": 2, "🏽": 1, "🇩": 1, "a🇩b": 3, "👍👍": 4, "👍🏻": 2, "👍🏿": 2, "🇦🇿": 2, "🇿🇦": 2, "🇦👍": 3, "a🇦🇿": 3,
		"❤\ufe0f\u200d🔥": 2, "\u2194\ufe0f": 2, "\x7f\u0080\u009f": 3, "\t\r\n": tabWidth + 1, "❤\ufe0f👍": 4} {
		if got := Width(s); got != want {
			t.Errorf("%q has width %d, want %d", s, got, want)
		}
	}
}

func TestClusters(t *testing.T) {
	for _, s := range []string{"🇦🇿", "🇿🇦", "🏴\U000e0067\U000e0062\U000e007f", "a\u200c", "\u1112\ud7b0", "\u1112\u1161\u11ff", "a\u20dd", "👩\u200d🚀"} {
		if r, n, _ := next(s); r != clusterLo || n != len(s) {
			t.Errorf("%+q is not one cluster but %d bytes of it", s, n)
		}
	}
	for _, r := range "é…─█⣿世한Ａ" {
		if !settled(r) {
			t.Errorf("%c is not settled", r)
		}
	}
	for _, r := range []rune{0x900, 0x2190, '→', '●', 0x25a0, 0x2900, 0x303f, 0x4dc0, '👍', clusterLo} {
		if settled(r) {
			t.Errorf("%U is settled", r)
		}
	}
	// In the last column combining characters need auto-wrap, but emoji must not have it.
	for s, want := range map[string]bool{"abe\u0301": true, "ae\u0301": false, "a👍🏽": false} {
		sc := NewScreen(3, 1)
		sc.View().Print(0, 0, Style{}, s)
		if got := strings.Contains(string(sc.Render(nil)), "\x1b[?7h"); got != want {
			t.Errorf("%q with auto-wrap: %v", s, got)
		}
	}
}

// TestScrollMore scrolls below and above rows that do not change.
func TestScrollMore(t *testing.T) {
	for _, title := range []string{"title", ""} {
		for _, indent := range []string{"", " "} {
			s := NewScreen(30, 9)
			e := newEmulator(t, 30, 9)
			for i, top := range []int{20, 21, 20, 23, 20} {
				s.Clear()
				v := s.View()
				if title != "" {
					v.CutTop(1).Print(0, 0, Style{}, title)
				}
				v.CutBottom(1).Print(0, 0, Style{}, "footer")
				for y := 0; y < v.H; y++ {
					v.Print(0, y, Style{}, fmt.Sprint(indent, top+y, " is the number of this row"))
				}
				out := string(s.Render(nil))
				e.write(out)
				if e.check(s); i > 0 && len(out) > 130 {
					t.Errorf("scrolling to %d takes %d bytes", top, len(out))
				}
			}
		}
	}
}

// TestTo256 looks for the nearest colour the slow way.
func TestTo256(t *testing.T) {
	var palette [256][3]int
	for i := 0; i < 216; i++ {
		for k, n := range []int{i / 36, i / 6 % 6, i % 6} {
			palette[16+i][k] = []int{0, 95, 135, 175, 215, 255}[n]
		}
	}
	for i := 232; i < 256; i++ {
		palette[i] = [3]int{8 + 10*(i-232), 8 + 10*(i-232), 8 + 10*(i-232)}
	}
	for rgb := 0; rgb < 1<<24; rgb += 4099 {
		dist := func(i int) (d int) {
			for k, c := range palette[i] {
				c -= rgb >> (16 - 8*k) & 0xff
				d += c * c
			}
			return d
		}
		best := 16
		for i := range palette {
			if i >= 16 && dist(i) < dist(best) {
				best = i
			}
		}
		if got := int(to256(RGB(uint32(rgb))) & 0xff); dist(got) != dist(best) {
			t.Fatalf("%06x becomes %d, but %d is nearer", rgb, got, best)
		}
	}
	for i := 0; i < 2000; i++ {
		if got := string(appendInt(nil, i)); got != fmt.Sprint(i) {
			t.Fatalf("%d is written as %s", i, got)
		}
	}
}

func TestKeepsInSight(t *testing.T) {
	s := NewScreen(12, 3)
	ta := TextArea{Text: "0\n1\n2\n3\n4\n5\n6\n7\n8\n9", Pos: 99}
	for i, step := range []struct {
		keys []Key
		want string
	}{
		{nil, "7\n8\n9"}, {[]Key{KeyUp, KeyUp}, "7\n8\n9"}, {[]Key{KeyUp}, "6\n7\n8"}, {[]Key{KeyDown, KeyDown}, "6\n7\n8"},
		{[]Key{Ctrl | KeyEnd, KeyBackspace, KeyBackspace}, "6\n7\n8"}, {[]Key{Ctrl | KeyHome}, "0\n1\n2"},
	} {
		press1(ta.Handle, step.keys...)
		s.Clear()
		if ta.Draw(s.View(), true); strings.TrimSpace(s.String()) != step.want {
			t.Errorf("step %d: got %q, want %q", i, s, step.want)
		}
	}
	text := strings.Repeat("aaa bbb ccc ddd\n", 9) + "end" // ten lines
	p := Viewport{Numbers: true, Wrap: true, Top: 4}
	p.Draw(s.View(), text) // needs a gutter of 3 columns
	s.Clear()
	p.Draw(s.View(), text)
	snapshot(t, s, " 3 aaa bbb\n   ccc ddd\n 4 aaa bbb")
	p.Draw(s.View().Sub(0, 0, 7, 3), text) // which makes it twice as many lines
	s.Clear()
	p.Draw(s.View(), text)
	snapshot(t, s, " 3 aaa bbb\n   ccc ddd\n 4 aaa bbb")
	p = Viewport{}
	p.Highlight([][]int{{40, 44}, {5, 6}})
	for _, left := range []int{32, 5} { // no further than needed
		if p.Draw(s.View(), strings.Repeat("x", 99)); p.Left != left {
			t.Errorf("scrolled right to %d, want %d", p.Left, left)
		}
		p.Next(1)
	}
}
