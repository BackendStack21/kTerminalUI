// Gallery shows every component, one per tab.
package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	ktui "github.com/BackendStack21/kTerminalUI"
)

var (
	bold   = ktui.Style{Attr: ktui.Bold}
	dim    = ktui.Style{Attr: ktui.Dim}
	border = ktui.Style{Fg: ktui.Blue}
)

// A tab is a pair of functions like the one that Term.Run takes.
type tab struct {
	name   string
	draw   func(v ktui.View)
	handle func(ev ktui.Event) bool // whether the event was used
	help   []ktui.Binding
}

var (
	next = ktui.Bind("next tab", ktui.KeyTab)
	prev = ktui.Bind("previous tab", ktui.Shift|ktui.KeyTab)
	more = ktui.Bind("all keys", ktui.KeyF1)
	quit = ktui.Bind("quit", ktui.KeyEsc, ktui.Ctrl|'c')
)

func main() {
	term, err := ktui.Open(ktui.Options{Mouse: true, Tick: 50 * time.Millisecond})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	term.Cursor = ktui.CursorBlinkingBar
	tabs := []tab{inputs(), editor(term), viewport(), markdown(), picker(), table(), tree(), files(), progress(), clocks(), pages()}
	current, help := 0, ktui.Help{}

	err = term.Run(func(v ktui.View) {
		head := v.CutTop(1)
		x := 1
		for i, t := range tabs {
			st := dim
			if i == current {
				st = ktui.Style{Attr: ktui.Bold | ktui.Reverse}
			}
			x = head.Print(x, 0, st, " "+t.name+" ")
		}
		t := &tabs[current]
		rows := 1
		if help.Full {
			rows = 4
		}
		help.Draw(v.CutBottom(rows).Inset(1, 0), t.help, []ktui.Binding{next, prev, more, quit})
		t.draw(v.Box(ktui.Rounded, border, t.name).Inset(1, 0))
	}, func(ev ktui.Event) bool {
		switch {
		case ev.Key != ktui.KeyEsc && tabs[current].handle(ev):
		case next.Is(ev):
			current = (current + 1) % len(tabs)
		case prev.Is(ev):
			current = (current + len(tabs) - 1) % len(tabs)
		case more.Is(ev):
			help.Full = !help.Full
		case quit.Is(ev):
			// The picker uses Esc to leave its filter.
			return tabs[current].handle(ev)
		}
		return true
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func inputs() tab {
	fields := []ktui.Input{
		{Hint: "a fruit", Suggest: []string{"apple", "apricot", "banana", "blueberry", "cherry"}},
		{Hint: "digits only", Limit: 12, Check: func(s string) error {
			if strings.Trim(s, "0123456789") != "" {
				return fmt.Errorf("%q is not a number", s)
			}
			return nil
		}},
		{Hint: "a secret", Mask: '•'},
	}
	focus := 0
	return tab{"input", func(v ktui.View) {
		for i := range fields {
			row := v.CutTop(2)
			row.CutLeft(10).Print(0, 0, bold, []string{"Fruit", "Number", "Password"}[i])
			fields[i].Style = ktui.Style{Bg: ktui.Index(236)}
			fields[i].Draw(row.CutLeft(24), i == focus)
			if err := fields[i].Err; err != nil {
				row.Print(1, 0, ktui.Style{Fg: ktui.Red}, err.Error())
			}
		}
	}, func(ev ktui.Event) bool {
		if ev.Kind == ktui.EventMouse {
			for i := range fields {
				if fields[i].Handle(ev) {
					focus = i
					return true
				}
			}
			return false
		}
		if fields[focus].Handle(ev) {
			return true
		}
		switch ev.Key {
		case ktui.KeyDown, ktui.KeyEnter:
			focus = (focus + 1) % len(fields)
		case ktui.KeyUp:
			focus = (focus + len(fields) - 1) % len(fields)
		default:
			return false
		}
		return true
	}, []ktui.Binding{ktui.Bind("field", ktui.KeyUp, ktui.KeyDown), ktui.Bind("complete", ktui.KeyRight)}}
}

func editor(term *ktui.Term) tab {
	cp := ktui.Bind("copy selection", ktui.Ctrl|'y')
	ta := ktui.TextArea{Numbers: true, Text: poem, Hint: "Write something"}
	return tab{"textarea", func(v ktui.View) {
		line, col := ta.Cursor()
		v.CutBottom(1).PrintRight(0, dim, fmt.Sprintf("line %d, column %d", line+1, col+1))
		ta.Draw(v, true)
	}, func(ev ktui.Event) bool {
		if cp.Is(ev) {
			term.Copy(ta.Selected())
			return true
		}
		return ta.Handle(ev)
	}, []ktui.Binding{{Help: "select", Label: "shift+move"}, cp}}
}

func viewport() tab {
	text := strings.Repeat(poem+"\n\n", 20)
	wrap := ktui.Bind("wrap", 'w')
	match := ktui.Bind("next match", 'n')
	vp := ktui.Viewport{Numbers: true, Mark: ktui.Style{Fg: ktui.Black, Bg: ktui.Yellow}}
	vp.Highlight(regexp.MustCompile(`(?i)gopher\w*`).FindAllStringIndex(text, -1))
	return tab{"viewport", func(v ktui.View) {
		status := v.CutBottom(1)
		vp.Draw(v, text)
		status.PrintRight(0, dim, fmt.Sprintf("%d%%", vp.Percent()))
	}, func(ev ktui.Event) bool {
		switch {
		case wrap.Is(ev):
			vp.Wrap = !vp.Wrap
		case match.Is(ev):
			vp.Next(1)
		default:
			return vp.Handle(ktui.Vi(ev))
		}
		return true
	}, []ktui.Binding{wrap, match}}
}

const readme = `# Markdown

A *viewport* that knows **Markdown**, such as [this](https://commonmark.org), and
` + "`code`" + `. Lines are wrapped to the width of the terminal.

1. Lists
   - in lists
2. ~~More~~

> Quotes, which can be long enough to go on in the next line, where the bar does, too.

| Column | Number |
|:-------|-------:|
| one    |      1 |
| two    |     22 |

` + "```go\nfunc main() { fmt.Println(\"scroll to the right if this does not fit into the terminal\") }\n```" + `

---

What it does not know, it shows: <b>HTML</b>.
`

func markdown() tab {
	md := ktui.Markdown{Heading: ktui.Style{Fg: ktui.Cyan, Attr: ktui.Bold}}
	return tab{"markdown", func(v ktui.View) {
		bar := v.CutRight(1)
		md.Draw(v, readme)
		bar.Scrollbar(md.Top, v.H, md.Lines())
	}, func(ev ktui.Event) bool { return md.Handle(ktui.Vi(ev)) }, nil}
}

func picker() tab {
	items := strings.Fields(strings.NewReplacer(",", "", ".", "").Replace(poem))
	p := ktui.Picker{Title: "Words", Items: "words"}
	p.Update(len(items), func(i int) string { return items[i] })
	return tab{"picker", func(v ktui.View) { p.Draw(v, nil) }, p.Handle, []ktui.Binding{ktui.Bind("filter", '/')}}
}

func table() tab {
	t := ktui.Table{Cols: []ktui.Column{{Title: "n", Width: 5, Right: true}, {Title: "square", Width: 9, Right: true}, {Title: "bar"}}}
	return tab{"table", func(v ktui.View) {
		t.Draw(v, 200, func(v ktui.View, row, col int) {
			switch col {
			case 0:
				v.PrintRight(0, ktui.Style{}, fmt.Sprint(row))
			case 1:
				v.PrintRight(0, ktui.Style{}, fmt.Sprint(row*row))
			case 2:
				v.Gauge(ktui.Style{Fg: ktui.Green}, float64(row*row)/(199*199))
			}
		})
	}, t.Handle, nil}
}

func tree() tab {
	leaf := func(names ...string) (kids []*ktui.Node) {
		for _, n := range names {
			kids = append(kids, &ktui.Node{Text: n})
		}
		return kids
	}
	roots := []*ktui.Node{
		{Text: "animals", Open: true, Kids: []*ktui.Node{
			{Text: "mammals", Open: true, Kids: leaf("gopher", "cat", "whale")},
			{Text: "birds", Kids: leaf("owl", "penguin")},
		}},
		{Text: "plants", Kids: leaf("fern", "oak")},
	}
	var t ktui.Tree
	return tab{"tree", func(v ktui.View) { t.Draw(v, roots) }, t.Handle,
		[]ktui.Binding{ktui.Bind("close, open", ktui.KeyLeft, ktui.KeyRight)}}
}

func files() tab {
	var f ktui.FilePicker
	return tab{"files", func(v ktui.View) {
		v.CutBottom(1).Print(0, 0, dim, "picked: "+f.Picked)
		f.Draw(v)
	}, f.Handle, []ktui.Binding{ktui.Bind("up", ktui.KeyLeft), ktui.Bind("open", ktui.KeyRight), ktui.Bind("pick", ktui.KeyEnter)}}
}

func progress() tab {
	smooth := ktui.Progress{From: ktui.RGB(0x5a56e0), To: ktui.RGB(0xee6ff8), Track: ktui.Style{Bg: ktui.Index(236)}, Smooth: true}
	plain := ktui.Progress{From: ktui.Green, NoPercent: true}
	at := 0.3
	spinners := []ktui.Spinner{ktui.SpinLine, ktui.SpinDot, ktui.SpinMiniDot, ktui.SpinJump, ktui.SpinPulse, ktui.SpinPoints,
		ktui.SpinGlobe, ktui.SpinMoon, ktui.SpinMonkey, ktui.SpinMeter, ktui.SpinHamburger, ktui.SpinEllipsis}
	return tab{"progress", func(v ktui.View) {
		smooth.Draw(v.CutTop(1), at)
		v.CutTop(1)
		plain.Draw(v.CutTop(1), at)
		v.CutTop(1)
		for i, s := range spinners {
			v.Col(i%6, 6).Print(0, i/6*2, ktui.Style{Fg: ktui.Magenta}, s.Frame(time.Now()))
		}
	}, func(ev ktui.Event) bool {
		switch ev.Key {
		case ktui.KeyRight:
			at = min(at+0.2, 1)
		case ktui.KeyLeft:
			at = max(at-0.2, 0)
		default:
			return false
		}
		return true
	}, []ktui.Binding{ktui.Bind("change", ktui.KeyLeft, ktui.KeyRight)}}
}

func clocks() tab {
	var sw ktui.Stopwatch
	tm := ktui.Timer{Timeout: 10 * time.Second}
	return tab{"clocks", func(v ktui.View) {
		v.Print(0, 0, bold, "Stopwatch  "+sw.Elapsed().Truncate(100*time.Millisecond).String())
		left := "Timer      " + tm.Left().Truncate(100*time.Millisecond).String()
		if tm.Done() {
			left = "Timer      time is up"
		}
		v.Print(0, 2, bold, left)
	}, func(ev ktui.Event) bool {
		switch ev.Key {
		case ' ':
			sw.Toggle()
			tm.Toggle()
		case 'r':
			sw.Reset()
			tm.Reset()
		default:
			return false
		}
		return true
	}, []ktui.Binding{ktui.Bind("start and stop", ' '), ktui.Bind("reset", 'r')}}
}

func pages() tab {
	lines := strings.Split(poem, "\n")
	p := ktui.Pager{PerPage: 3}
	return tab{"pager", func(v ktui.View) {
		from, to := p.Bounds(len(lines))
		for i, l := range lines[from:to] {
			v.Print(0, i, ktui.Style{}, l)
		}
		p.Draw(v.Sub(0, 4, v.W, 1))
	}, p.Handle, []ktui.Binding{ktui.Bind("page", ktui.KeyLeft, ktui.KeyRight)}}
}

const poem = `A gopher sat down at a terminal late,
with nothing to import and no one to wait.
"One write for a frame, and a select for the keys,
a table of widths for the 漢字," said he.

The gophers around him brought modules in stacks.
He handed them all of the megabytes back,
then drew them a box, with a title, in style,
and closed it, restoring the shell with a smile.`
