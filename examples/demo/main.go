// Demo shows every widget in a small process monitor with made-up data.
package main

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	ktui "github.com/BackendStack21/kTerminalUI"
)

var (
	accent = ktui.Style{Fg: ktui.RGB(0x7dcfff), Attr: ktui.Bold}
	border = ktui.Style{Fg: ktui.RGB(0x565f89)}
	dim    = ktui.Style{Attr: ktui.Dim}
	bar    = ktui.Style{Bg: ktui.RGB(0x24283b)}
)

type proc struct {
	pid  int
	name string
	cpu  float64
	mem  int
}

type app struct {
	term   *ktui.Term
	table  ktui.Table
	filter ktui.Input
	typing bool
	about  bool
	status string

	procs []proc
	shown []int // indices into procs that match the filter
	cpu   [4][]float64
	ticks int
}

func main() {
	term, err := ktui.Open(ktui.Options{Mouse: true, Tick: 100 * time.Millisecond})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	a := &app{term: term, status: "ready"}
	a.filter.Hint = "press / to filter"
	a.table.Sel = ktui.Style{Fg: ktui.White, Bg: ktui.RGB(0x3d59a1), Attr: ktui.Bold}
	a.table.Head = ktui.Style{Fg: ktui.RGB(0xbb9af7), Attr: ktui.Bold}
	a.table.Cols = []ktui.Column{
		{Title: "PID", Width: 6, Right: true},
		{Title: "COMMAND"},
		{Title: "CPU%", Width: 6, Right: true},
		{Title: "LOAD", Width: 12},
		{Title: "MEM", Width: 8, Right: true},
	}
	names := []string{"postgres", "nginx: worker", "node", "東京サーバ", "redis", "go build", "café ☕", "sshd"}
	for i := 0; i < 500; i++ {
		a.procs = append(a.procs, proc{100 + 7*i, names[i%len(names)], rand.Float64() * 40, rand.Intn(900)})
	}
	a.match()

	// Work that takes long belongs in a goroutine that reports back with Post.
	go func() {
		time.Sleep(2 * time.Second)
		term.Post("background job done")
	}()

	if err := term.Run(a.draw, a.handle); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func (a *app) draw(v ktui.View) {
	head := v.CutTop(1).Paint(bar)
	head.Print(head.Print(1, 0, accent, "ktui")+1, 0, dim, "demo")
	head.PrintRight(0, dim, a.status+" ")

	foot := v.CutBottom(1).Paint(bar)
	x := 1
	for _, k := range []string{"/ filter", "↑↓ move", "e edit", "? about", "^Z suspend", "q quit"} {
		key, label, _ := strings.Cut(k, " ")
		x = foot.Print(x, 0, accent, key) + 1
		x = foot.Print(x, 0, dim, label) + 2
	}

	charts := v.CutTop(min(6, v.H/2))
	for i := range a.cpu {
		in := charts.Col(i, len(a.cpu)).Box(ktui.Rounded, border, "cpu"+strconv.Itoa(i))
		load := 0.0
		if n := len(a.cpu[i]); n > 0 {
			load = a.cpu[i][n-1]
		}
		st := ktui.Style{Fg: heat(load)}
		g := in.CutBottom(1)
		g.CutRight(5).PrintRight(0, st, strconv.Itoa(int(load*100))+"%")
		g.Gauge(ktui.Style{Fg: heat(load), Bg: ktui.RGB(0x24283b)}, load)
		in.Spark(st, a.cpu[i], 1)
	}

	main := v.Box(ktui.Rounded, border, fmt.Sprintf("processes %d/%d", len(a.shown), len(a.procs)))
	search := main.CutTop(1)
	search.CutLeft(2).Print(0, 0, accent, "/")
	a.filter.Draw(search, a.typing)
	a.table.Draw(main, len(a.shown), func(v ktui.View, row, col int) {
		p := a.procs[a.shown[row]]
		switch col {
		case 0:
			v.PrintRight(0, dim, strconv.Itoa(p.pid))
		case 1:
			v.Print(0, 0, ktui.Style{}, p.name)
		case 2:
			v.PrintRight(0, ktui.Style{}, strconv.FormatFloat(p.cpu, 'f', 1, 64))
		case 3:
			v.Gauge(ktui.Style{Fg: heat(p.cpu / 40)}, p.cpu/40)
		case 4:
			v.PrintRight(0, ktui.Style{}, strconv.Itoa(p.mem)+" MB")
		}
	})

	if a.about {
		box := v.Center(46, 9).Paint(ktui.Style{Bg: ktui.RGB(0x1f2335)})
		box = box.Box(ktui.Double, accent, "about").Inset(1, 0)
		box.Text(ktui.Style{}, "Everything on this screen is redrawn from scratch ten times a second. "+
			"Only the cells that changed are sent to the terminal.\n\nPress any key.", 0)
	}
}

func (a *app) handle(ev ktui.Event) bool {
	switch ev.Kind {
	case ktui.EventTick:
		a.tick()
		return true
	case ktui.EventUser:
		a.status = ev.Data.(string)
		return true
	}
	if ev.Key == ktui.Ctrl|'c' {
		return false
	}
	if a.about {
		a.about = ev.Kind != ktui.EventKey
		return true
	}
	if a.typing {
		if ev.Key == ktui.KeyEnter || ev.Key == ktui.KeyEsc {
			a.typing = false
			return true
		}
		if a.filter.Handle(ev) {
			a.match()
			return true
		}
	}
	if a.table.Handle(ev) {
		return true
	}
	switch ev.Key {
	case 'q', ktui.KeyEsc:
		return false
	case '/':
		a.typing = true
	case '?':
		a.about = true
	case 'j':
		a.table.Move(1)
	case 'k':
		a.table.Move(-1)
	case ktui.Ctrl | 'z':
		a.term.Suspend()
	case 'e':
		editor := os.Getenv("EDITOR")
		if editor == "" {
			editor = "vi"
		}
		a.term.Pause(func() {
			cmd := exec.Command(editor)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				a.status = err.Error()
			}
		})
	}
	return true
}

func (a *app) match() {
	a.shown = a.shown[:0]
	for i, p := range a.procs {
		if strings.Contains(p.name, a.filter.Text) {
			a.shown = append(a.shown, i)
		}
	}
}

func (a *app) tick() {
	a.ticks++
	for i := range a.cpu {
		t := float64(a.ticks) / 10 * (1 + float64(i)/3)
		load := 0.5 + 0.35*math.Sin(t) + 0.15*rand.Float64()
		if a.cpu[i] = append(a.cpu[i], load); len(a.cpu[i]) > 500 {
			a.cpu[i] = a.cpu[i][100:]
		}
	}
	for i := range a.procs {
		if rand.Intn(10) == 0 {
			a.procs[i].cpu = min(max(a.procs[i].cpu+rand.Float64()*6-3, 0), 40)
		}
	}
}

func heat(f float64) ktui.Color {
	switch {
	case f > 0.8:
		return ktui.RGB(0xf7768e)
	case f > 0.5:
		return ktui.RGB(0xe0af68)
	}
	return ktui.RGB(0x9ece6a)
}
