package ktui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// looks returns what m shows, with the parts that have a style in brackets after
// letters for what it is.
func looks(m *Markdown) string {
	var b strings.Builder
	for i, row := range strings.Split(m.Shown(), "\n") {
		at := 0
		for _, sp := range m.line(i) {
			look := ""
			for k, c := range "bdiukrs" {
				if sp.Style.Attr&(1<<k) != 0 {
					look += string(c)
				}
			}
			if sp.Style.Fg == Yellow {
				look += "c"
			}
			fmt.Fprintf(&b, "%s%s{%s}", row[at:sp.From], look, row[sp.From:sp.To])
			at = sp.To
		}
		b.WriteString(row[at:] + "\n")
	}
	return b.String()
}

func TestMarkdown(t *testing.T) {
	for _, tt := range []struct {
		name string
		w    int
		in   string
		want []string
	}{
		{"nothing", 20, "", []string{""}},
		{"blank", 20, "\n \n\n", []string{""}},
		{"headings", 20, "# a\n## b #\ntext\n### c#\nd\n==\ne\nf\n---\n#no\n####### no", []string{"bu{a}", "b{b}", "text", "b{c#}", "bu{d}", "b{e f}", "#no ####### no"}},
		{"blank lines", 20, "\n\na\n\n\n\nb\n- c\n\nd\n\n", []string{"a", "", "b", "• c", "", "d"}},
		{"emphasis", 40, "*a* **b** ***c*** _d_ __e__ ~~f~~ *g **h***", []string{"i{a} b{b} bi{c} i{d} b{e} s{f} i{g }bi{h}"}},
		{"none", 50, "a * b * c snake_case_name 2*3 ~a~ \\*a\\* \\ש **", []string{"a * b * c snake_case_name 2*3 ~a~ *a* \\ש **"}},
		{"thirds", 40, "*a**b**c* **a*b*c**", []string{"i{a}bi{b}i{c} b{a}bi{b}b{c}"}},
		{"code", 40, "`` a`b `` `*c*` `d", []string{"c{a`b} c{*c*} `d"}},
		{"entities", 40, "&lt;b&gt; &copy; &#27;[31m &nope; & &amp;lt; `&amp;`", []string{"<b> © \x1b[31m &nope; & &lt; c{&amp;}"}},
		{"links", 60, "[a](http://b) [http://b](http://b) [c](#c) [](d) [e](<f g> 'h') <http://i>", []string{"u{a}d{ (http://b)} u{http://b} u{c} u{d} u{e}d{ (f g)} u{http://i}"}},
		{"link that lies", 60, "[http://bank](http://thief)", []string{"u{http://bank}d{ (http://thief)}"}},
		{"in links", 60, "**[a *b*](c)** [d [e](f)](g) *h [i*](j)", []string{"bu{a }biu{b}bd{ (c)} [d u{e}d{ (f)}](g) *h u{i*}d{ (j)}"}},
		{"images", 60, "![a](b.png) ![](c.png) [![d](e)](f)", []string{"u{a} u{c.png} u{d}d{ (f)}"}},
		{"no links", 60, "[a] [b][c] ](d) [e](f g) [h](i <j k>", []string{"[a] [b][c] ](d) [e](f g) [h](i <j k>"}},
		{"line breaks", 40, "a\nb  \nc\\\nd", []string{"a b", "c", "d"}},
		{"wrapping", 10, "aaa *bbb ccc* ddd", []string{"aaa i{bbb}", "i{ccc} ddd"}},
		{"list", 12, "- a\n- bbbb cccc dddd\n  - e\n\n    f\n+ g", []string{"• a", "• bbbb cccc", "  dddd", "  • e", "    ", "    f", "• g"}},
		{"numbers", 20, "3. a\n3. b\n   1) c\n1. d\n\ne\n\n8. f", []string{"3. a", "4. b", "   1) c", "5. d", "", "e", "", "8. f"}},
		{"numbers begin again", 20, "4. a\n\ntext\n1. b\n\n7.\n===\n1. c", []string{"4. a", "", "text", "1. b", "", "2. ", "===", "1. c"}},
		{"numbers after others", 20, "1. a\n2. b\n\nNext:\n1. c\n2. d\n```\n```\n5. e", []string{"1. a", "2. b", "", "Next:", "1. c", "2. d", "5. e"}},
		{"numbers after a table", 20, "1. a\n\nb|c\n-|-\nd|e\n1. f", []string{"1. a", "", "b{b}d{ │ }b{c}", "d{──┼──}", "dd{ │ }e", "1. f"}},
		{"tabs", 20, "-\tone\n\t-\ttwo\n1.\ta\n\n\tb\n\n\t```\n\tx\n\t```", []string{"• one", "  • two", "1. a", "   ", "   b", "   ", "     c{x}"}},
		{"addresses that show", 60, "[`a.md`](a.md) [http://a/*b*](http://a/*b*) [** **](c) [`d`e](de) [f]()", []string{"uc{a.md} u{http://a/}iu{b}d{ (http://a/*b*)} u{** **}d{ (c)} uc{d}u{e} u{f}"}},
		{"not addresses", 60, "a <**b** c f<T:Clone>(x) <@user> <!--a:b--> <a@b.c> <a@> <1a:b>", []string{"a <b{b} c f<T:Clone>(x) <@user> <!--a:b--> u{a@b.c} <a@> <1a:b>"}},
		{"titles", 60, "[a](b (t)) [c](d 't') [e](f (g(h))", []string{"u{a}d{ (b)} u{c}d{ (d)} [e](f (g(h))"}},
		{"indented after a table", 20, "a|b\n-|-\n    ```\n    # x\n\n**y**", []string{"b{a}  d{ │ }b{b}", "d{────┼──}", "```", "# x", "", "b{y}"}},
		{"empty items end", 20, "+ + \n\n    a", []string{"• • ", "  ", "  a"}},
		{"backslashes at the end", 20, "a\\\\\\\nb", []string{"a\\", "b"}},
		{"line breaks from entities", 20, "a&#10;&#10;&#10;b&#9;c", []string{"a   b c"}},
		{"runs of blanks", 12, "a" + strings.Repeat(" ", 99) + "b  c `d  e" + strings.Repeat(" ", 99) + "f`", []string{"a           ", "b  c c{d  e   }", "c{f}"}},
		{"blanks in cells", 20, "a|b\n-|-\nc" + strings.Repeat(" ", 99) + "d|e", []string{"b{a}               d{ │ }b{b}", "d{─────────────────┼──}", "c               d{ │ }e", "d               d{ │ }"}},
		{"escaped addresses", 100, `[wiki](https://en.wikipedia.org/wiki/Go_\(game\)) [a](b\)c) [http://a/?b&amp;c](http://a/?b&amp;c) [c](d "t\"u") [e](<f\>g>) [h](i (t\)u)) [j](k\l\\)`, []string{"u{wiki}d{ (https://en.wikipedia.org/wiki/Go_(game))} u{a}d{ (b)c)} u{http://a/?b&c} u{c}d{ (d)} u{e}d{ (f>g)} u{h}d{ (i)} u{j}d{ (k\\l\\)}"}},
		{"not entities", 60, "f(&params;) &copyright; &notify; &semi;&#59;&lt;&ngE; &; &#x; &\\&amp;", []string{"f(&params;) &copyright; &notify; ;;<≧̸ &; &#x; &&amp;"}},
		{"links in images", 60, "![a [b](c) d](e) [x [y](z) w](v) [![i](j) k](l)", []string{"u{a b}du{ (c)}u{ d} [x u{y}d{ (z)} w](v) u{i k}d{ (l)}"}},
		{"images in images", 60, strings.Repeat("![", 102) + "a" + strings.Repeat("](u)", 102), []string{"u{a}"}},
		{"empty items", 20, "-\n- a\n-\n\n  b", []string{"• ", "• a", "• ", "", "b"}},
		{"not a list", 20, "a\n2. b\n-c", []string{"a 2. b -c"}},
		{"quote", 12, "> a\nb\n>\n> > c dddd eeee\n\n> f", []string{"d{│ }a b", "d{│ }", "d{│ │ }c dddd", "d{│ │ }eeee", "", "d{│ }f"}},
		{"fence", 10, "```go\n*a*\n\n  long long long\n````\nb\n- ~~~\n  c\n  ```\n\nd", []string{"  c{*a*}", "  ", "  c{  long long long}", "b", "•   c{c}", "    c{```}", "    ", "d"}},
		{"indented", 20, "    a\n\n\tb\n\nc\n    d", []string{"  c{a}", "", "  c{b}", "", "c d"}},
		{"rules", 12, "***\n- - -\n__ _", []string{"d{────────────}", "d{────────────}", "d{────────────}"}},
		{"table", 40, "| a | b |c|\n|--|:-:|-:|\n|ddd|eee|`x\\|y`|\n f | \\| \n\ng", []string{"b{a}  d{ │ } b{b} d{ │ }  b{c}", "d{────┼─────┼────}", "dddd{ │ }eeed{ │ }c{x|y}", "f  d{ │ } |", "", "g"}},
		{"narrow table", 24, "a|b\n-|-\none two three four|five six seven eight nine\n", []string{"b{a}         d{ │ }b{b}", "d{───────────┼───────────}", "one two   d{ │ }five six", "three fourd{ │ }seven", "          d{ │ }eight nine"}},
		{"table after a list", 20, "- a\nb|c\n-|-\nd|e\n- f", []string{"• a", "b{b}d{ │ }b{c}", "d{──┼──}", "dd{ │ }e", "• f"}},
		{"not a table", 40, "a|b\n-\n\nc|d\n-|-|-\n", []string{"b{a|b}", "", "c|d -|-|-"}},
		{"not a fence", 40, "- a\n```b```\nc", []string{"• a c{b} c"}},
		{"html", 40, "<b>a</b> <!-- c -->", []string{"<b>a</b> <!-- c -->"}},
	} {
		var m Markdown
		s := NewScreen(tt.w, 5)
		m.Draw(s.View(), tt.in)
		want := strings.Join(tt.want, "\n") + "\n"
		if got := looks(&m); got != want {
			t.Errorf("%s: %q is\n%swant\n%s", tt.name, tt.in, got, want)
		}
		m = Markdown{}
		m.Draw(s.View(), strings.ReplaceAll(tt.in, "\n", "\r\n"))
		if got := looks(&m); got != want {
			t.Errorf("%s, with CR LF: %q is\n%swant\n%s", tt.name, tt.in, got, want)
		}
	}
}

func TestMarkdownStyles(t *testing.T) {
	m := Markdown{Heading: Style{Fg: Red}, Link: Style{Fg: Green}, Code: Style{Bg: Blue}, Line: Style{Fg: White}}
	s := NewScreen(40, 3)
	draw := func() string {
		s.Clear()
		m.Draw(s.View(), "## a *b* `c` [d](e)")
		return string(s.Render(nil))
	}
	s.Render(nil)
	if got, want := draw(), "\x1b[31ma\x1b[C\x1b[3mb\x1b[C\x1b[0;31;44mc\x1b[C\x1b[32;49md\x1b[C\x1b[37m(e)"; !strings.Contains(got, want) {
		t.Errorf("%q, want %q in it", got, want)
	}
	m.Link = Style{Fg: Blue}
	if got := draw(); !strings.Contains(got, "\x1b[34md") {
		t.Errorf("%q, want a blue link", got)
	}
}

func TestMarkdownScrolls(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 50; i++ {
		fmt.Fprintf(&b, "%d. word%d and some more words to have it wrapped\n", i+1, i+1)
	}
	text := b.String()
	wide, narrow := NewScreen(60, 5), NewScreen(20, 5)
	m := Markdown{Viewport: Viewport{Top: 30}}
	first := func() string { return strings.Split(m.Shown(), "\n")[m.Top] }
	m.Draw(wide.View(), text)
	if got := first(); !strings.Contains(got, "word31 ") {
		t.Fatalf("at %q", got)
	}
	for i := 0; i < 5; i++ {
		m.Draw(narrow.View(), text)
		if got := first(); !strings.Contains(got, "word31 ") {
			t.Fatalf("at %q after making it narrow", got)
		}
		m.Draw(narrow.View().Sub(0, 0, 0, 0), text)
		m.Draw(wide.View(), text)
		if got := first(); !strings.Contains(got, "word31 ") {
			t.Fatalf("at %q after making it wide", got)
		}
	}
	m.Follow = true
	m.Handle(Event{Kind: EventKey, Key: KeyEnd})
	for _, more := range []string{"51. `cod", "e`\n\n| a", " |\n|-", "--|\n", "| b\n"} {
		text += more
		if m.Draw(narrow.View(), text); !m.AtEnd() {
			t.Fatalf("does not follow at %q", more)
		}
	}
	m.Highlight([][]int{{0, 1}})
	if m.Draw(narrow.View(), text); m.Top != 0 {
		t.Errorf("highlight is at the top, not at %d", m.Top)
	}
	if n := testing.AllocsPerRun(50, func() { m.Draw(narrow.View(), text) }); n != 0 {
		t.Errorf("%v allocations for a frame that is the same", n)
	}
}

// markdownBombs are for repeating. They make a careless implementation slow.
var markdownBombs = []string{"[", "]", "![", "[a](", "](", "](a", "](<", "](a \"", "](a '", "*", "* ", "*a ", " *a", "a* ", "*a **a ",
	"a*b**", "_a ", "~~a ", "**a~~b_c", "`", "`a", "``a`", "<", "<a:", "<a", "&", "&a", "&#", "\\", "> ", ">", ">\n", "- ", "- - ", "-\n",
	"1. ", "1. a\n", "    a\n", "a\n\n", "a\n", "a  \n", "---\n", "***\n", "# \n", "#", "```\n", "~~~\n", "|", "|\n", "|a", "|-", "|-|\n",
	"a|b\n-|-\n", "a|b\n-|-\n\n", "a|b|c\n", "- a\n  ", " ", "\t", "\n", "\u0301", "漢", "\xff", "&nbsp;", "\\|", "[a](u)", "[](u)", "[*", "*[",
	"*[a](b)*", "a_", "===\n", "a\n=\n", "\r\n", "`\n", "=\n", "-|\n"}

func TestMarkdownBombs(t *testing.T) {
	const size = 1 << 17
	bombs := map[string]string{}
	for _, s := range markdownBombs {
		bombs[s] = strings.Repeat(s, size/len(s))
	}
	cols, line := strings.Repeat("|a", markdownCols), strings.Repeat("|-", markdownCols)
	bombs["one cell after another"] = cols + "\n" + line + "\n" + strings.Repeat("|\n", size/2)
	bombs["long cell"] = cols + "\n" + line + "\n" + strings.Repeat("|", markdownCols) + strings.Repeat("a", size)
	bombs["wide tables"] = strings.Repeat(cols+"\n"+line+"\n\n", size/130)
	bombs["too many columns"] = strings.Repeat("|a", size/4) + "\n" + strings.Repeat("|-", size/4)
	bombs["deep"] = strings.Repeat("> ", 100) + strings.Repeat("a\n", size/2)
	bombs["deep list"] = strings.Repeat("99999999. ", 100) + strings.Repeat("a ", size/2)
	bombs["nested"] = strings.Repeat("*a ", size/6) + strings.Repeat("a* ", size/6)
	bombs["unlike"] = strings.Repeat("**a ", size/8) + strings.Repeat("a* a_ ", size/12)
	var ticks strings.Builder
	for i := 1; ticks.Len() < size; i++ {
		ticks.WriteString(strings.Repeat("`", i) + "a")
	}
	bombs["ticks"] = ticks.String()
	bombs["images in images"] = strings.Repeat("![", size/6) + "a" + strings.Repeat("](u)", size/6)
	bombs["links and images"] = strings.Repeat("[![a](u)](u)", size/12)
	bombs["titles"] = strings.Repeat("](a (", size/5)
	for name, s := range bombs {
		for _, w := range []int{1, 100} {
			var m Markdown
			draw := func(s string) time.Duration {
				m = Markdown{}
				begin := time.Now()
				m.Draw(NewScreen(w, 5).View(), s)
				return time.Since(begin)
			}
			if part := draw(s[:len(s)/4]); draw(s) > 8*part+time.Second/5 {
				t.Errorf("%q takes %v, a quarter of it %v", name, draw(s), part)
			}
			if n := len(m.Shown()); n > 100*len(s) {
				t.Errorf("%q becomes %d times as long", name, n/len(s))
			}
		}
	}
}

func TestAddressCannotHideItsEnd(t *testing.T) {
	for _, blank := range []string{"&#10;", "&NewLine;", "&#9;", "&#13;", "&#32;", "&nbsp;", "\u00a0", "\u3000", "\u2003", "&#8232;", "\u2800", "\u115f", "\U0001d159", "\U00013442"} {
		for _, address := range []string{"https://bank.com" + strings.Repeat(blank, 300) + "@evil.com/", "<https://bank.com" + strings.Repeat(blank, 300) + "@evil.com/>"} {
			var m Markdown
			s := NewScreen(40, 5)
			m.Draw(s.View(), "Log in [here]("+address+").")
			if !strings.Contains(s.String(), "bank") || !strings.Contains(s.String(), "evil.com") && !strings.Contains(s.String(), "%") {
				t.Errorf("%q:\n%s", blank, s)
			}
		}
	}
}

func TestMarkdownResize(t *testing.T) {
	var m Markdown
	text := "|a|b|\n|-|-|\n|" + strings.Repeat("c    ", 99) + "|" + strings.Repeat("d ", 99) + "|\n\n" + strings.Repeat("\\\n", 50) + "a" + strings.Repeat(" ", 999) + "b\n" + strings.Repeat("c\n\n", 50)
	wide, narrow := NewScreen(40, 5), NewScreen(15, 5)
	m.Draw(wide.View(), text)
	for top := 0; top < m.Lines()-5; top++ {
		m.Top = top
		m.Draw(wide.View(), text)
		m.Draw(narrow.View(), text)
		m.Draw(wide.View(), text)
		if m.Top != top {
			t.Errorf("scrolled from %d to %d", top, m.Top)
		}
	}
}

// What is not visible must not cost anything.
func TestLongLinesAreCheap(t *testing.T) {
	line := strings.Repeat("x", 1<<20)
	s := NewScreen(80, 9)
	m := Markdown{}
	p := Viewport{Spans: func(int) []Span { return []Span{{0, len(line), Style{Fg: Red}}, {len(line), len(line) + 1, Style{}}} }}
	p.Highlight([][]int{{5, len(line)}})
	for name, draw := range map[string]func(){
		"markdown": func() { m.Draw(s.View(), "```\n"+line) },
		"viewport": func() { p.Draw(s.View(), line) },
	} {
		draw()
		text := m.last.source
		if name == "markdown" {
			draw = func() { m.Draw(s.View(), text) }
		}
		begin := time.Now()
		for i := 0; i < 20; i++ {
			draw()
		}
		if d := time.Since(begin); d > 100*time.Millisecond {
			t.Errorf("%s: 20 frames take %v", name, d)
		}
	}
}

// FuzzMarkdownContract verifies what does not depend on the meaning of the text. That
// is what TestMarkdown in bench is for.
func FuzzMarkdownContract(f *testing.F) {
	for i, s := range markdownBombs {
		f.Add(byte(i*7), byte(i), strings.Repeat(s, 9))
	}
	f.Add(byte(9), byte(20), "# a\n- b\n  > c *d*\n\n1. e\n\n|f|g|\n|-|-|\n|h|i\n\n```\nj\n```\n[k](l \"m\") <http://n> &amp;")
	f.Fuzz(func(t *testing.T, width, cut byte, text string) {
		if len(text) > 5000 {
			return
		}
		w := int(width)%90 + 1
		s := NewScreen(w, 9)
		code := Style{Fg: Green}
		m := Markdown{Code: code}
		m.Draw(s.View(), text)
		checkBuffer(t, s)
		shown := m.Shown()
		rows := strings.Split(shown, "\n")
		if len(rows) != m.Lines() || len(rows) != max(len(m.rows), 1) {
			t.Fatalf("%d rows, %d lines, %d in %q", len(m.rows), m.Lines(), len(rows), shown)
		}
		for i, row := range rows {
			last, isCode := 0, false
			for _, sp := range m.line(i) {
				if sp.From < last || sp.To <= sp.From || sp.To > len(row) || sp.Style == (Style{}) {
					t.Fatalf("span %+v after %d in %q", sp, last, row)
				}
				last = sp.To
				isCode = isCode || sp.Style.Fg == code.Fg
			}
			if n := Width(row); n > max(w, 10+5*len(text)) || n > w && w > 9 && !isCode && !strings.ContainsAny(text, "|>-+*0123456789") {
				t.Fatalf("%q is %d wide, not %d", row, n, w)
			}
		}
		if len(shown) > 400*len(text) {
			t.Fatalf("%d bytes became %d", len(text), len(shown))
		}

		// The text is the same whatever the width, but wrapped cells are side by side,
		// so in a table only the characters are.
		content := func(s string) string {
			s = strings.Map(func(r rune) rune {
				if strings.ContainsRune(" \n─│┼", r) {
					return -1
				}
				return r
			}, s)
			if strings.Contains(text, "|") {
				all := []rune(s)
				slices.Sort(all)
				s = string(all)
			}
			return s
		}
		again := Markdown{Code: code}
		again.Draw(NewScreen(200, 9).View(), text)
		if a, b := content(shown), content(again.Shown()); a != b && utf8.ValidString(text) {
			t.Fatalf("%q is\n%q, but if it is wide\n%q", text, a, b)
		}

		// What was drawn before does not matter.
		again.Draw(s.View(), text[:int(cut)%(len(text)+1)])
		again.Draw(s.View(), text)
		if a, b := looks(&m), looks(&again); a != b {
			t.Fatalf("%q is\n%s, but if it grew\n%s", text, a, b)
		}

		// Resizing does not scroll.
		m.Top = int(cut) % len(rows)
		m.Draw(s.View(), text)
		top := m.Top
		m.Draw(NewScreen(max(w/2, 1), 9).View(), text)
		m.Draw(s.View(), text)
		if m.Top != top && m.Top < top-1 {
			t.Fatalf("scrolled from %d to %d of %d", top, m.Top, len(rows))
		}
	})
}
