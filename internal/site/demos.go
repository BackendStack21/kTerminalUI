package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	ktui "github.com/BackendStack21/kTerminalUI"
)

// demo is a component in use. What is between the comments "show" and "end" is the
// code that the page shows next to it.
type demo struct {
	id, title, intro string
	api              []string // types to document in this section
	w, h             int
	draw             func(v ktui.View)
	handle           func(ev ktui.Event) bool
	script           []step
	poster           int // how many steps to take for the picture that is shown at first
}

// step is something that happens after a time, and leads to a new frame.
type step struct {
	after time.Duration
	ev    ktui.Event
	do    func()
}

const (
	quick = 110 * time.Millisecond
	calm  = 550 * time.Millisecond
	slow  = 1500 * time.Millisecond
)

// press makes steps of keys.
func press(after time.Duration, keys ...ktui.Key) (steps []step) {
	for _, k := range keys {
		steps = append(steps, step{after: after, ev: ktui.Event{Kind: ktui.EventKey, Key: k}})
	}
	return steps
}

func typing(s string) (steps []step) {
	for _, r := range s {
		steps = append(steps, press(quick, ktui.Key(r))...)
	}
	return steps
}

func times(n int, k ktui.Key) (keys []ktui.Key) {
	for ; n > 0; n-- {
		keys = append(keys, k)
	}
	return keys
}

func script(parts ...[]step) (all []step) {
	for _, p := range parts {
		all = append(all, p...)
	}
	return all
}

// animate calls do n times.
func animate(n int, every time.Duration, do func(i int)) (steps []step) {
	for i := 0; i < n; i++ {
		i := i
		steps = append(steps, step{after: every, do: func() { do(i) }})
	}
	return steps
}

var (
	bold  = ktui.Style{Attr: ktui.Bold}
	dim   = ktui.Style{Attr: ktui.Dim}
	field = ktui.Style{Bg: ktui.Index(236)}
)

func demos(dir string) []demo {
	return []demo{
		monitor(), counter(), input(), textArea(), viewport(), markdown(), list(), picker(), table(), tree(), files(dir),
		progress(), gauges(), spinners(), clocks(), pager(), help(), layout(),
	}
}

// monitor is what the top of the page shows: several components at work together.
func monitor() demo {
	type proc struct {
		pid  int
		name string
		cpu  float64
		mem  int
	}
	var procs []proc
	for i := 0; i < 63; i++ {
		name := []string{"postgres", "gopls", "nginx: worker", "東京サーバ", "redis", "go build", "sshd"}[i%7]
		procs = append(procs, proc{100 + 7*i, name, 20 + 17*math.Sin(float64(i)*1.9), 40 + i*i*7919%860})
	}
	border := ktui.Style{Fg: ktui.Index(244)}
	heat := func(f float64) ktui.Style {
		switch {
		case f > 0.75:
			return ktui.Style{Fg: ktui.Red}
		case f > 0.45:
			return ktui.Style{Fg: ktui.Yellow}
		}
		return ktui.Style{Fg: ktui.Green}
	}
	table := ktui.Table{
		List: ktui.List{Sel: ktui.Style{Bg: ktui.Index(237), Attr: ktui.Bold}},
		Cols: []ktui.Column{{Title: "PID", Width: 4, Right: true}, {Title: "COMMAND"}, {Title: "CPU%", Width: 5, Right: true}, {Title: "LOAD", Width: 9}, {Title: "MEM", Width: 6, Right: true}},
	}
	filter := ktui.Input{Hint: "press / to filter"}
	typing := false
	var cpu [2][]float64
	tick := func(int) {
		for i := range cpu {
			t := float64(len(cpu[i])) * (0.23 + 0.09*float64(i))
			cpu[i] = append(cpu[i], 0.5+0.3*math.Sin(t)+0.15*math.Sin(t*3.7))
		}
		for i := range procs {
			if (i*31+len(cpu[0]))%6 == 0 {
				procs[i].cpu = 20 + 17*math.Sin(float64(i)*1.9+float64(len(cpu[0]))/9)
			}
		}
	}
	for i := 0; i < 40; i++ {
		tick(0)
	}
	draw := func(v ktui.View) {
		keys := v.CutBottom(1)
		(&ktui.Help{}).Draw(keys, []ktui.Binding{ktui.Bind("move", ktui.KeyUp, ktui.KeyDown), ktui.Bind("filter", '/'), ktui.Bind("quit", 'q')})
		charts := v.CutTop(5)
		for i, c := range cpu {
			now := c[len(c)-1]
			in := charts.Col(i, 2).Box(ktui.Rounded, border, "cpu"+strconv.Itoa(i))
			row := in.CutBottom(1)
			row.CutRight(5).PrintRight(0, heat(now), fmt.Sprintf("%.0f%%", now*100))
			track := heat(now)
			track.Bg = ktui.Index(238)
			row.Gauge(track, now)
			in.Spark(ktui.Style{Fg: ktui.Blue}, c, 1)
		}
		var shown []proc
		for _, p := range procs {
			if strings.Contains(p.name, filter.Text) {
				shown = append(shown, p)
			}
		}
		in := v.Box(ktui.Rounded, border, fmt.Sprintf("processes %d/%d", len(shown), len(procs)))
		search := in.CutTop(1)
		search.CutLeft(2).Print(0, 0, ktui.Style{Fg: ktui.Cyan, Attr: ktui.Bold}, "/")
		filter.Draw(search, typing)
		table.Draw(in, len(shown), func(v ktui.View, row, col int) {
			p := shown[row]
			switch col {
			case 0:
				v.PrintRight(0, dim, strconv.Itoa(p.pid))
			case 1:
				v.Print(0, 0, ktui.Style{}, p.name)
			case 2:
				v.PrintRight(0, ktui.Style{}, strconv.FormatFloat(p.cpu, 'f', 1, 64))
			case 3:
				v.Gauge(heat(p.cpu/40), p.cpu/40)
			case 4:
				v.PrintRight(0, ktui.Style{}, strconv.Itoa(p.mem)+"M")
			}
		})
	}
	handle := func(ev ktui.Event) bool {
		if typing && filter.Handle(ev) {
			return true
		}
		switch ev.Key {
		case '/', ktui.KeyEnter:
			typing = ev.Key == '/'
		case ktui.KeyEsc:
			typing = false
			filter.Set("")
		default:
			return table.Handle(ev)
		}
		return true
	}
	const every = 200 * time.Millisecond
	return demo{id: "monitor", title: "a process monitor", w: 50, h: 18, draw: draw, handle: handle,
		intro: "Two charts of processor load above a table of processes that is being filtered.",
		script: script(animate(10, every, tick), press(calm, times(3, ktui.KeyDown)...), animate(5, every, tick), press(calm, '/'),
			press(calm, 'g', 'o'), animate(12, every, tick), press(calm, ktui.KeyEsc), animate(6, every, tick))}
}

func counter() demo {
	n := 0
	// show counter
	// This is the program in the README, which the page shows next to the preview.
	draw := func(v ktui.View) {
		in := v.Center(30, 3).Box(ktui.Rounded, ktui.Style{Fg: ktui.Cyan}, "counter")
		in.PrintCenter(0, ktui.Style{Attr: ktui.Bold}, strconv.Itoa(n))
	}
	handle := func(ev ktui.Event) bool {
		switch ev.Key {
		case ktui.KeyUp:
			n++
		case ktui.KeyDown:
			n--
		case 'q', ktui.Ctrl | 'c':
			return false
		}
		return true
	}
	// end
	return demo{id: "counter", w: 36, h: 5, draw: draw, handle: handle,
		script: script(press(calm, times(5, ktui.KeyUp)...), press(calm, times(5, ktui.KeyDown)...))}
}

func input() demo {
	// show input
	fields := []ktui.Input{
		{Hint: "a fruit", Suggest: []string{"apple", "apricot", "banana"}},
		{Hint: "digits only", Check: func(s string) error {
			if strings.Trim(s, "0123456789") != "" {
				return errors.New("not a number")
			}
			return nil
		}},
		{Hint: "a secret", Mask: '•'},
	}
	focus := 0

	draw := func(v ktui.View) {
		for i := range fields {
			row := v.CutTop(2)
			row.CutLeft(10).Print(0, 0, bold, []string{"Fruit", "Amount", "Password"}[i])
			fields[i].Style = field
			fields[i].Draw(row.CutLeft(18), i == focus)
			if err := fields[i].Err; err != nil {
				row.Print(1, 0, ktui.Style{Fg: ktui.Red}, err.Error())
			}
		}
	}
	handle := func(ev ktui.Event) bool {
		if fields[focus].Handle(ev) {
			return true
		}
		if ev.Key == ktui.KeyEnter {
			focus = (focus + 1) % len(fields)
		}
		return true
	}
	// end
	return demo{id: "input", title: "Input", w: 44, h: 6, draw: draw, handle: handle,
		intro: "A line of text with completion, validation, masking and the editing keys of a shell.",
		api:   []string{"Input"},
		script: script(typing("apr"), press(slow, ktui.KeyRight), press(calm, ktui.KeyEnter), typing("12x"), press(slow, ktui.KeyBackspace),
			press(calm, ktui.KeyEnter), typing("hunter2"), press(slow, ktui.KeyEnter)), poster: 8}
}

func textArea() demo {
	// show textarea
	ta := ktui.TextArea{
		Text:    "Dear gopher,\n\nthank you for the 漢字 and the 🚀.\nThey arrived in one write.",
		Numbers: true,
	}

	draw := func(v ktui.View) {
		line, col := ta.Cursor()
		status := fmt.Sprintf("%d:%d  %d selected", line+1, col+1, len(ta.Selected()))
		v.CutBottom(1).PrintRight(0, dim, status)
		ta.Draw(v, true)
	}
	handle := ta.Handle
	// end
	return demo{id: "textarea", title: "TextArea", w: 44, h: 8, draw: draw, handle: handle,
		intro: "An editor with selection, line numbers and word wrap. Emoji, CJK and combining marks count as one character each.",
		api:   []string{"TextArea"},
		script: script(press(calm, ktui.KeyDown, ktui.KeyDown), press(quick, times(3, ktui.Ctrl|ktui.KeyRight)...),
			press(calm, ktui.Ctrl|ktui.Shift|ktui.KeyRight, ktui.Ctrl|ktui.Shift|ktui.KeyRight, ktui.Ctrl|ktui.Shift|ktui.KeyRight),
			typing(" the many gophers"), press(slow, ktui.Ctrl|'w', ktui.Ctrl|'w', ktui.Ctrl|'w')), poster: 7}
}

func viewport() demo {
	text := "INFO  listening on :8080\nINFO  GET /index.html 200\nWARN  slow query: 1.2 s, which is far too long for this\nINFO  GET /login 200"
	levels := map[string]ktui.Color{"INFO": ktui.Green, "WARN": ktui.Yellow, "FAIL": ktui.Red}
	// show viewport
	log := ktui.Viewport{
		Follow: true, // like tail -f
		Wrap:   true,
		Mark:   ktui.Style{Fg: ktui.Black, Bg: ktui.Yellow},
		Spans: func(line int) []ktui.Span {
			level, _, _ := strings.Cut(strings.Split(text, "\n")[line], " ")
			return []ktui.Span{{From: 0, To: 4, Style: ktui.Style{Fg: levels[level]}}}
		},
	}
	find := regexp.MustCompile("GET")

	draw := func(v ktui.View) { log.Draw(v, text) }
	handle := func(ev ktui.Event) bool {
		switch ev.Key {
		case '/':
			log.Highlight(find.FindAllStringIndex(text, -1))
		case 'n':
			log.Next(1)
		default:
			return log.Handle(ev)
		}
		return true
	}
	// end
	more := []string{"INFO  GET /gopher.png 200", "FAIL  GET /secret 403", "INFO  GET /about 200", "INFO  shutting down", "INFO  bye"}
	return demo{id: "viewport", title: "Viewport", w: 44, h: 7, draw: draw, handle: handle,
		intro: "Text of any length: wrapping, styled spans, search marks, and following a log that grows.",
		api:   []string{"Viewport", "Span"},
		script: script(animate(len(more), calm, func(i int) { text += "\n" + more[i] }),
			press(slow, '/'), press(calm, 'n', 'n', 'n'), press(slow, ktui.KeyEnd)), poster: 7}
}

func markdown() demo {
	answer := "## Two gophers\n\nThey *talk* over a **channel**, see\n[the tour](https://go.dev/tour):\n\n```go\nc := make(chan string)\ngo func() { c <- \"hi\" }()\n```\n\n1. One sends\n2. The other waits\n   - no locks\n\n| gopher | says |\n|--------|-----:|\n| Ada    | `hi` |\n| Rob    |      |\n\n> Share memory by communicating.\n"
	text := ""
	// show markdown
	doc := ktui.Markdown{Viewport: ktui.Viewport{Follow: true}}

	draw := func(v ktui.View) {
		bar := v.CutRight(1)
		doc.Draw(v, text) // text grows as the answer arrives
		bar.Scrollbar(doc.Top, v.H, doc.Lines())
	}
	handle := doc.Handle
	// end
	n := 3
	return demo{id: "markdown", title: "Markdown", w: 44, h: 10, draw: draw, handle: handle,
		intro: "Shows Markdown while it is still being written. The text may come from anywhere: it cannot do more than look bad.",
		api:   []string{"Markdown"},
		script: script(animate((len(answer)+n-1)/n, 60*time.Millisecond, func(i int) { text = answer[:min((i+1)*n, len(answer))] }),
			press(slow, ktui.KeyHome), press(calm, times(4, ktui.KeyDown)...)), poster: 60}
}

func list() demo {
	names := []string{"Ada Lovelace", "Alan Turing", "Barbara Liskov", "Dennis Ritchie", "Edsger Dijkstra", "Grace Hopper", "Ken Thompson", "Margaret Hamilton", "Rob Pike"}
	// show list
	var l ktui.List

	draw := func(v ktui.View) {
		l.Draw(v, len(names), func(v ktui.View, i int) {
			v.CutLeft(4).PrintRight(0, dim, strconv.Itoa(i+1))
			v.Print(1, 0, ktui.Style{}, names[i])
		})
	}
	handle := l.Handle
	// end
	return demo{id: "list", title: "List", w: 30, h: 6, draw: draw, handle: handle,
		intro:  "Draws only the rows that are visible, so a million of them cost as much as ten.",
		api:    []string{"List"},
		script: script(press(300*time.Millisecond, times(8, ktui.KeyDown)...), press(slow, ktui.KeyHome)), poster: 3}
}

func picker() demo {
	files := []string{"edit.go", "input.go", "list.go", "render.go", "screen.go", "term.go", "term_darwin.go", "term_linux.go", "text.go", "view.go", "widgets.go"}
	// show picker
	p := ktui.Picker{Title: "Files", Items: "files"}
	p.Update(len(files), func(i int) string { return files[i] })

	draw := func(v ktui.View) { p.Draw(v, nil) }
	handle := func(ev ktui.Event) bool {
		if ev.Key == ktui.KeyEnter && p.Index() >= 0 {
			// open files[p.Index()]
		}
		return p.Handle(ev)
	}
	// end
	return demo{id: "picker", title: "Picker", w: 34, h: 9, draw: draw, handle: handle,
		intro:  "A list with a title, a fuzzy filter and a count.",
		api:    []string{"Picker"},
		script: script(press(slow, '/'), typing("tex"), press(slow, ktui.KeyBackspace, ktui.KeyDown), press(calm, ktui.KeyDown), press(slow, ktui.KeyEsc, ktui.KeyEsc)), poster: 4}
}

func table() demo {
	// show table
	t := ktui.Table{
		Cols: []ktui.Column{
			{Title: "n", Width: 4, Right: true},
			{Title: "square", Width: 8, Right: true},
			{Title: "share"}, // takes the rest
		},
		List: ktui.List{Sel: ktui.Style{Bg: ktui.Index(238)}},
	}

	draw := func(v ktui.View) {
		t.Draw(v, 200, func(v ktui.View, row, col int) {
			switch col {
			case 0:
				v.PrintRight(0, ktui.Style{}, strconv.Itoa(row))
			case 1:
				v.PrintRight(0, ktui.Style{}, strconv.Itoa(row*row))
			case 2:
				v.Gauge(ktui.Style{Fg: ktui.Green}, float64(row*row)/(199*199))
			}
		})
	}
	handle := t.Handle
	// end
	return demo{id: "table", title: "Table", w: 40, h: 8, draw: draw, handle: handle,
		intro:  "A cell is a view, so it can hold anything that can be drawn.",
		api:    []string{"Table", "Column"},
		script: script(press(calm, ktui.KeyDown, ktui.KeyDown), press(calm, times(6, ktui.KeyPgDn)...), press(slow, ktui.KeyEnd), press(slow, ktui.KeyHome)), poster: 5}
}

func tree() demo {
	leaf := func(names ...string) (kids []*ktui.Node) {
		for _, n := range names {
			kids = append(kids, &ktui.Node{Text: n})
		}
		return kids
	}
	// show tree
	roots := []*ktui.Node{
		{Text: "animals", Open: true, Kids: []*ktui.Node{
			{Text: "mammals", Kids: leaf("gopher", "whale")},
			{Text: "birds", Kids: leaf("owl", "penguin")},
		}},
		{Text: "plants", Kids: leaf("fern", "oak")},
	}
	var t ktui.Tree

	draw := func(v ktui.View) { t.Draw(v, roots) }
	handle := t.Handle
	// end
	return demo{id: "tree", title: "Tree", w: 30, h: 8, draw: draw, handle: handle,
		intro: "Nodes that open and close. The cursor stays on its node when others come and go.",
		api:   []string{"Tree", "Node"},
		script: script(press(calm, ktui.KeyDown, ktui.KeyRight, ktui.KeyDown, ktui.KeyDown, ktui.KeyDown, ktui.KeyRight, ktui.KeyDown),
			press(calm, ktui.KeyLeft, ktui.KeyLeft, ktui.KeyUp, ktui.KeyLeft, ktui.KeyUp)), poster: 7}
}

func files(dir string) demo {
	// A project with fixed sizes and dates.
	for name, size := range map[string]int{"project/cmd/main.go": 1280, "project/cmd/flags.go": 512, "project/go.mod": 61, "project/README.md": 7168, "project/server.go": 23552} {
		name = filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			panic(err)
		}
		if err := os.WriteFile(name, make([]byte, size), 0o644); err != nil {
			panic(err)
		}
		at := time.Date(2026, 12, 1+size%20, 12, 0, 0, 0, time.UTC)
		os.Chtimes(name, at, at)
		os.Chtimes(filepath.Dir(name), at, at)
	}
	if err := os.Chtimes(filepath.Join(dir, "project/cmd"), time.Unix(1796126400, 0), time.Unix(1796126400, 0)); err != nil {
		panic(err)
	}
	if err := os.Chdir(dir); err != nil {
		panic(err)
	}
	// show filepicker
	f := ktui.FilePicker{Dir: "project", Ext: []string{".go"}}

	draw := func(v ktui.View) {
		v.CutBottom(1).Print(0, 0, dim, "picked: "+f.Picked)
		f.Draw(v)
	}
	handle := f.Handle
	// end
	return demo{id: "filepicker", title: "FilePicker", w: 46, h: 7, draw: draw, handle: handle,
		intro: "Walks through directories and picks a file, or a directory. Anything else is dimmed.",
		api:   []string{"FilePicker"},
		// Left would show where the directory is on the machine that runs this.
		script: script(press(calm, times(3, ktui.KeyDown)...), press(slow, ktui.KeyEnter), press(calm, ktui.KeyHome, ktui.KeyRight, ktui.KeyDown),
			press(slow, ktui.KeyEnter)), poster: 4}
}

func progress() demo {
	done := 0.0
	// show progress
	smooth := ktui.Progress{
		From:  ktui.RGB(0x2f6df6),
		To:    ktui.RGB(0xff7a59),
		Track: ktui.Style{Bg: ktui.Index(236)},
	}
	plain := ktui.Progress{From: ktui.Green}

	draw := func(v ktui.View) {
		smooth.Draw(v.CutTop(1), done)
		v.CutTop(1)
		plain.Draw(v.CutTop(1), done)
	}
	// end
	return demo{id: "progress", title: "Progress", w: 40, h: 3, draw: draw,
		intro:  "Eight steps per column, with a gradient if you like. Set Smooth and it glides to new values.",
		api:    []string{"Progress"},
		script: animate(50, 60*time.Millisecond, func(i int) { done = float64(i+1) / 50 }), poster: 33}
}

func gauges() demo {
	var load []float64
	at := 0
	sample := func(int) {
		at++
		x := float64(at)
		load = append(load, 0.5+0.3*math.Sin(x/5)+0.18*math.Sin(x/1.7))
	}
	for i := 0; i < 60; i++ {
		sample(0)
	}
	// show gauge
	draw := func(v ktui.View) {
		now := load[len(load)-1]
		top := v.CutTop(1)
		top.CutRight(5).PrintRight(0, bold, fmt.Sprintf("%.0f%%", now*100))
		top.Gauge(ktui.Style{Fg: ktui.Yellow}, now)
		v.Inset(0, 1).Spark(ktui.Style{Fg: ktui.Cyan}, load, 1)
	}
	// end
	return demo{id: "gauge", title: "Gauge, Spark", w: 40, h: 6, draw: draw,
		intro:  "Charts for a corner of the screen. They are methods of a view, as are Box, Text and Scrollbar.",
		script: animate(44, 120*time.Millisecond, sample)}
}

func spinners() demo {
	now := time.Unix(0, 0)
	// show spinner
	all := []ktui.Spinner{
		ktui.SpinLine, ktui.SpinDot, ktui.SpinMiniDot, ktui.SpinJump, ktui.SpinPulse, ktui.SpinPoints,
		ktui.SpinMeter, ktui.SpinEllipsis, ktui.SpinHamburger, ktui.SpinGlobe, ktui.SpinMoon, ktui.SpinMonkey,
	}
	draw := func(v ktui.View) {
		for i, s := range all {
			v.Col(i%6, 6).PrintCenter(i/6*2, ktui.Style{Fg: ktui.Magenta}, s.Frame(now))
		}
	}
	// end
	return demo{id: "spinner", title: "Spinner", w: 36, h: 3, draw: draw,
		intro:  "Twelve presets, or your own frames. A spinner has no state: it asks what time it is.",
		api:    []string{"Spinner"},
		script: animate(40, 80*time.Millisecond, func(i int) { now = now.Add(80 * time.Millisecond) }), poster: 13}
}

func clocks() demo {
	// show stopwatch
	var watch ktui.Stopwatch
	egg := ktui.Timer{Timeout: 3 * time.Second}

	draw := func(v ktui.View) {
		v.Print(0, 0, bold, "Stopwatch "+watch.Elapsed().Truncate(time.Second/10).String())
		if egg.Done() {
			v.Print(0, 1, ktui.Style{Fg: ktui.Green}, "Timer     done")
		} else {
			v.Print(0, 1, bold, "Timer     "+egg.Left().Truncate(time.Second/10).String())
		}
	}
	handle := func(ev ktui.Event) bool {
		if ev.Key == ' ' {
			watch.Toggle()
			egg.Toggle()
		}
		return true
	}
	// end
	return demo{id: "stopwatch", title: "Stopwatch, Timer", w: 26, h: 2, draw: draw, handle: handle,
		intro: "Neither runs in a goroutine or sends messages. They are read when a frame is drawn.",
		api:   []string{"Stopwatch", "Timer"},
		script: script(press(slow, ' '), animate(34, 100*time.Millisecond, func(i int) {
			// The one component that depends on real time.
			for watch.Elapsed() < time.Duration(i+1)*100*time.Millisecond+20*time.Millisecond {
				time.Sleep(time.Millisecond)
			}
		}), press(calm, ' '))}
}

func pager() demo {
	lines := strings.Split("A gopher sat down at a terminal late,\nwith nothing to import and no one to wait.\n“One write for a frame, one select for the keys,\nand a table of widths for the 漢字,” said he.\nHe drew them a box, with a title, in style,\nthen closed it, restoring the shell with a smile.", "\n")
	// show pager
	p := ktui.Pager{PerPage: 2}

	draw := func(v ktui.View) {
		from, to := p.Bounds(len(lines))
		for i, line := range lines[from:to] {
			v.Print(0, i, ktui.Style{}, line)
		}
		p.Draw(v.CutBottom(1))
	}
	handle := p.Handle
	// end
	return demo{id: "pager", title: "Pager", w: 50, h: 4, draw: draw, handle: handle,
		intro:  "Pages, for those who prefer them to scrolling.",
		api:    []string{"Pager"},
		script: script(press(slow, ktui.KeyRight, ktui.KeyRight, ktui.KeyLeft, ktui.KeyLeft))}
}

func help() demo {
	// show help
	move := ktui.Bind("move", ktui.KeyUp, ktui.KeyDown)
	open := ktui.Bind("open", ktui.KeyEnter)
	more := ktui.Bind("help", '?')
	quit := ktui.Bind("quit", 'q', ktui.Ctrl|'c')
	var h ktui.Help

	draw := func(v ktui.View) {
		h.Draw(v, []ktui.Binding{move, open}, []ktui.Binding{more, quit})
	}
	handle := func(ev ktui.Event) bool {
		if more.Is(ev) {
			h.Full = !h.Full
		}
		return !quit.Is(ev)
	}
	// end
	return demo{id: "help", title: "Help, Binding", w: 50, h: 2, draw: draw, handle: handle,
		intro:  "The same bindings decide what a key does and tell the user about it.",
		api:    []string{"Help", "Binding"},
		script: press(slow, '?', '?'), poster: 1}
}

func layout() demo {
	// show view
	draw := func(v ktui.View) {
		head := v.CutTop(1).Paint(ktui.Style{Fg: ktui.Black, Bg: ktui.Cyan})
		head.PrintCenter(0, bold, "CutTop(1)")
		side := v.CutLeft(14).Box(ktui.Rounded, dim, "CutLeft")
		side.Text(ktui.Style{}, "Text wraps at the edge of its view.", 0)
		for i := 0; i < 2; i++ {
			v.Col(i, 2).Box(ktui.Rounded, ktui.Style{Fg: ktui.Magenta}, fmt.Sprintf("Col(%d, 2)", i))
		}
	}
	// end
	return demo{id: "view", title: "View", w: 46, h: 8, draw: draw,
		intro: "Layout is cutting strips off a rectangle. What is drawn on a view cannot leave it.",
		api:   []string{"View", "Border"}}
}
