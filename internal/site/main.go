// Site writes the landing page, docs/index.html. The previews are what the library
// draws, the documentation is that of its source, and the code next to the previews is
// the code that makes them, so none of it can be out of date:
//
//	go run ./internal/site
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/scanner"
	"go/token"
	"html"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template"
	"time"

	ktui "github.com/BackendStack21/kTerminalUI"
)

const (
	module = "github.com/BackendStack21/kTerminalUI"
	source = "https://" + module + "/blob/HEAD/"
)

var (
	//go:embed page.html
	page string
	//go:embed style.css
	style string
	//go:embed player.js
	player string
)

func main() {
	log.SetFlags(0)
	out, err := build(".")
	if err == nil {
		err = os.WriteFile("docs/index.html", out, 0o644)
	}
	if err != nil {
		log.Fatal(err)
	}
}

// build returns the page for the module in dir.
func build(dir string) ([]byte, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	old, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	defer os.Chdir(old) // the file picker shows a relative path
	time.Local = time.UTC
	a, err := readAPI(dir)
	if err != nil {
		return nil, err
	}
	code, err := snippets(filepath.Join(dir, "internal/site/demos.go"))
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "ktui")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	type section struct{ ID, Title, Intro, Preview, Code, API string }
	var sections []section
	movies := map[string]*movie{}
	for _, d := range demos(tmp) {
		m := record(d)
		s := section{ID: d.id, Title: d.title, Intro: d.intro, Preview: m.html(d), Code: highlight(code[d.id])}
		if s.Code == "" {
			return nil, fmt.Errorf("no code for %s", d.id)
		}
		for _, name := range d.api {
			s.API += a.typ(name)
		}
		switch d.id {
		case "spinner":
			s.API += a.vars("SpinDot")
		case "view":
			s.API += a.vars("Rounded")
		case "gauge":
			s.API = a.methods("View", "Gauge", "Spark", "Scrollbar")
		}
		if len(m.Frames) > 0 {
			movies[d.id] = m
		}
		sections = append(sections, s)
	}
	type group struct{ Title, API string }
	rest := []group{
		{"The terminal", a.typ("Term") + a.vars("ErrTerminated") + a.typ("Options")},
		{"Events and keys", a.typ("Event") + a.typ("EventKind") + a.typ("Key")},
		{"Style", a.typ("Style") + a.typ("Color") + a.typ("Attr") + a.typ("Colors")},
		{"The screen, for tests and other backends", a.typ("Screen") + a.typ("CursorShape")},
		{"Text", a.function("Width") + a.function("RuneWidth") + a.function("Wrap") + a.function("Fuzzy")},
	}
	if list := a.missing(); list != nil {
		return nil, fmt.Errorf("not on the page: %v", list)
	}

	src, err := readSource(dir)
	if err != nil {
		return nil, err
	}
	bench, err := readNumbers(filepath.Join(dir, "README.md"))
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(movies)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	funcs := template.FuncMap{"num": func(n int) string {
		if n < 1000 {
			return strconv.Itoa(n)
		}
		return fmt.Sprintf("%d,%03d", n/1000, n%1000)
	}}
	err = template.Must(template.New("").Funcs(funcs).Parse(page)).Execute(&b, map[string]any{
		"Style": style, "Player": player, "Movies": strings.ReplaceAll(string(data), "</", `<\/`),
		"Counter": sections[0], "Sections": sections[1:], "Rest": rest, "Source": src, "Bench": bench,
		"Link": source,
	})
	return b.Bytes(), err
}

// movie is a recorded session.
type movie struct {
	Frames []frame `json:"f"`

	first *pic
	rows  []string
}

type frame struct {
	Wait  int               `json:"d"`           // ms before it
	Key   string            `json:"k,omitempty"` // what was pressed
	Bytes int               `json:"b"`           // sent to the terminal
	Rows  map[string]string `json:"r,omitempty"` // that changed
}

// record runs a demo.
func record(d demo) *movie {
	m := &movie{}
	term := ktui.NewScreen(d.w, d.h) // gets the differences, as a real one does
	show := func() (*pic, int) {
		s := ktui.NewScreen(d.w, d.h)
		d.draw(s.View())
		term.Clear()
		d.draw(term.View())
		return play(d.w, d.h, string(s.Render(nil))), len(term.Render(nil))
	}
	rows := func(p *pic) (rows []string) {
		for y := 0; y < d.h; y++ {
			rows = append(rows, p.row(y))
		}
		return rows
	}
	m.first, _ = show()
	m.rows = rows(m.first)
	last := m.rows
	for _, s := range d.script {
		f := frame{Wait: int(s.after / time.Millisecond), Rows: map[string]string{}}
		if s.do != nil {
			s.do()
		} else {
			d.handle(s.ev)
			f.Key = s.ev.Key.String()
		}
		p, n := show()
		f.Bytes = n
		now := rows(p)
		for y := range now {
			if now[y] != last[y] {
				f.Rows[strconv.Itoa(y)] = now[y]
			}
		}
		last = now
		m.Frames = append(m.Frames, f)
	}
	return m
}

func (m *movie) html(d demo) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<figure class="term" data-demo="%s"><svg viewBox="-10 -10 %d %d" style="max-width:%dpx" role="img" aria-label="%s"><g>`,
		d.id, d.w*cw+20, d.h*ch+20, d.w*cw+20, html.EscapeString("Preview of "+strings.TrimSpace(d.title+" "+d.id)))
	for y, r := range m.rows {
		fmt.Fprintf(&b, `<g transform="translate(0 %d)">%s</g>`, y*ch, r)
	}
	b.WriteString("</g></svg>")
	if len(m.Frames) > 0 {
		b.WriteString(`<figcaption hidden><button type="button">Play</button><kbd></kbd><span></span></figcaption>`)
	}
	return b.String() + "</figure>"
}

// methods renders some methods of a type, which appear again with the type itself.
func (a *api) methods(typ string, names ...string) (s string) {
	for _, t := range a.pkg.Types {
		for _, m := range t.Methods {
			for _, n := range names {
				if t.Name == typ && m.Name == n {
					s += strings.Replace(a.fn(m, typ+"."), ` id="`, ` data-id="`, 1)
				}
			}
		}
	}
	return s
}

// code is the source of the library.
type code struct {
	Files        []*file
	Lines, Tests int
	Unsafe       int
	Imports      []string
	Fuzz         []string
	Map          string // of all lines, as SVG
	W, H         int
}

type file struct {
	Name, About string
	Lines       int
	Unsafe      []int // line numbers
	kinds       []lineKind
}

type lineKind struct{ indent, width, kind int } // kind is 0 for code, 1 for a comment, 2 for unsafe

var abouts = map[string]string{
	"doc.go": "Package comment", "edit.go": "Input, TextArea, Viewport", "input.go": "Bytes from the terminal to events",
	"list.go": "List, Picker, Table, Tree, FilePicker", "render.go": "Differences between frames to bytes",
	"screen.go": "Cells and styles", "term.go": "Terminal modes, signals, the event loop", "term_darwin.go": "macOS constants",
	"term_linux.go": "Linux constants", "text.go": "Widths, wrapping, clusters", "view.go": "Clipping, layout, printing",
	"widgets.go": "Progress, Spinner, clocks, Pager, Help",
}

func readSource(dir string) (*code, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	c := &code{}
	imports := map[string]bool{}
	fuzz := regexp.MustCompile(`(?m)^func (Fuzz\w+)\(f \*testing\.F`)
	for _, name := range names {
		src, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		n := bytes.Count(src, []byte("\n"))
		if strings.HasSuffix(name, "_test.go") {
			c.Tests += n
			for _, m := range fuzz.FindAllSubmatch(src, -1) {
				c.Fuzz = append(c.Fuzz, string(m[1]))
			}
			continue
		}
		f := &file{Name: filepath.Base(name), Lines: n}
		if f.About = abouts[f.Name]; f.About == "" {
			return nil, fmt.Errorf("what is %s about?", f.Name)
		}
		f.scan(src, imports)
		c.Lines += n
		c.Unsafe += len(f.Unsafe)
		c.Files = append(c.Files, f)
	}
	sort.Strings(c.Fuzz)
	for i := range imports {
		c.Imports = append(c.Imports, i)
	}
	sort.Strings(c.Imports)
	c.draw()
	return c, nil
}

// scan finds out what kind each line is of.
func (f *file) scan(src []byte, imports map[string]bool) {
	for _, l := range strings.Split(strings.TrimSuffix(string(src), "\n"), "\n") {
		t := strings.TrimLeft(l, "\t")
		k := lineKind{indent: 4 * (len(l) - len(t)), width: ktui.Width(t)}
		if strings.HasPrefix(t, "//") {
			k.kind = 1
		}
		f.kinds = append(f.kinds, k)
	}
	fset := token.NewFileSet()
	file := fset.AddFile("", -1, len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, 0)
	importing := false
	for {
		pos, tok, lit := s.Scan()
		switch tok {
		case token.EOF:
			return
		case token.IMPORT:
			importing = true
		case token.TYPE, token.CONST, token.VAR, token.FUNC:
			importing = false
		case token.STRING:
			if importing {
				imports[strings.Trim(lit, `"`)] = true
			}
		case token.IDENT:
			if n := file.Line(pos); lit == "unsafe" && f.kinds[n-1].kind != 2 {
				f.kinds[n-1].kind = 2
				f.Unsafe = append(f.Unsafe, n)
			}
		}
	}
}

// draw makes a map with a stroke for every line of code.
func (c *code) draw() {
	const perCol, colW, lineH = 232, 46, 2
	var b strings.Builder
	at := 0
	for _, f := range c.Files {
		if at%perCol > perCol-20 { // do not begin at the very bottom
			at += perCol - at%perCol
		}
		var paths [3]strings.Builder
		for _, k := range f.kinds {
			x, y := at/perCol*colW, at%perCol*lineH
			w := min(k.width, 80-k.indent) / 2
			if k.kind == 2 {
				w = max(w, 24)
			}
			if w > 0 {
				fmt.Fprintf(&paths[k.kind], "M%d %dh%d", x+k.indent/2, y+1, w)
			}
			at++
		}
		fmt.Fprintf(&b, `<a href="%s%s"><title>%s, %d lines: %s</title>`, source, f.Name, f.Name, f.Lines, f.About)
		for i, class := range []string{"code", "comment", "unsafe"} {
			if paths[i].Len() > 0 {
				fmt.Fprintf(&b, `<path class="%s" d="%s"/>`, class, paths[i].String())
			}
		}
		b.WriteString("</a>")
		at += 5
	}
	c.Map, c.W, c.H = b.String(), (at/perCol+1)*colW, perCol*lineH
}

// numbers is the table of benchmark results in the README.
type numbers struct {
	About string
	Heads []string
	Rows  []row
	Times []scene
}

type row struct {
	What  string
	Cells []string
	Best  []bool
}

type scene struct {
	What string
	Bars []bar
}

type bar struct {
	Name, Value string
	Percent     float64
}

func readNumbers(name string) (*numbers, error) {
	src, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	_, s, ok := strings.Cut(string(src), "## Numbers\n\n")
	if !ok {
		return nil, fmt.Errorf("no numbers in %s", name)
	}
	about, s, _ := strings.Cut(s, "\n\n")
	n := &numbers{About: strings.ReplaceAll(about, "\n", " ")}
	table, _, _ := strings.Cut(s, "\n\n")
	most := 0.0
	kind := ""
	for i, line := range strings.Split(table, "\n") {
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		switch i {
		case 0:
			n.Heads = cells[1:]
			continue
		case 1:
			continue
		}
		r := row{What: html.EscapeString(cells[0])}
		if strings.HasPrefix(r.What, "**") {
			kind = strings.Trim(strings.SplitAfter(r.What, "** ")[0], "* ")
			r.What = strings.Replace(strings.Replace(r.What, "**", "<b>", 1), "**", "</b>", 1)
		}
		sc := scene{What: strings.TrimPrefix(strings.TrimPrefix(cells[0], "**time** "), "when ")}
		for j, c := range cells[1:] {
			v := strings.Trim(c, "*")
			r.Cells, r.Best = append(r.Cells, v), append(r.Best, v != c)
			if kind == "time" {
				us, err := strconv.ParseFloat(strings.TrimSuffix(v, " µs"), 64)
				if err != nil {
					return nil, err
				}
				most = max(most, us)
				sc.Bars = append(sc.Bars, bar{n.Heads[j], v, us})
			}
		}
		if kind == "time" {
			n.Times = append(n.Times, sc)
		}
		n.Rows = append(n.Rows, r)
	}
	for _, s := range n.Times {
		for i := range s.Bars {
			s.Bars[i].Percent = s.Bars[i].Percent / most * 100
		}
	}
	return n, nil
}
