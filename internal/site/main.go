// Site writes the landing page and what goes with it to docs. The previews are what the library
// draws, the documentation is that of its source, and the code next to the previews is
// the code that makes them, so none of it can be out of date:
//
//	go run ./internal/site
package main

import (
	"bytes"
	_ "embed"
	"encoding/base64"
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
	site   = "https://ktui.21no.de/"
)

var (
	//go:embed page.html
	page string
	//go:embed style.css
	style string
	//go:embed player.js
	player string
	//go:embed card.html
	card string
	//go:embed icon.svg
	icon string
)

func main() {
	log.SetFlags(0)
	out, err := build(".")
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) == 2 && os.Args[1] == "-card" { // see card.js
		fmt.Print(out["card.html"])
		return
	}
	delete(out, "card.html")
	for name, s := range out {
		if err := os.WriteFile(filepath.Join("docs", name), []byte(s), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

// build returns the files of the site for the module in dir.
func build(dir string) (map[string]string, error) {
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
	var parts []part
	movies := map[string]*movie{}
	program, err := example(filepath.Join(dir, "README.md"))
	if err != nil {
		return nil, err
	}
	code["counter"] = program
	for _, d := range demos(tmp) {
		m := record(d)
		s := section{ID: d.id, Title: d.title, Intro: d.intro, Preview: m.html(d), Code: highlight(code[d.id])}
		if s.Code == "" && d.id != "monitor" {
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
		if len(sections) > 2 {
			parts = append(parts, part{d.id, d.title, d.intro, code[d.id], d.api})
		}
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
	short, long, err := a.llms(program, parts, commas(strconv.Itoa(src.Lines)))
	if err != nil {
		return nil, err
	}
	about := fmt.Sprintf("A terminal UI (TUI) library for Go with zero dependencies: %d components such as inputs, tables, trees and fuzzy pickers, in %s lines. For Linux and macOS.",
		len(parts), commas(strconv.Itoa(src.Lines)))
	ld, err := json.Marshal(map[string]any{
		"@context": "https://schema.org", "@type": "SoftwareSourceCode", "name": "ktui", "alternateName": "kTerminalUI", "description": about,
		"url": site, "image": site + "card.png", "codeRepository": "https://" + module, "license": "https://opensource.org/license/mit",
		"programmingLanguage": "Go", "runtimePlatform": []string{"Linux", "macOS"}, "keywords": "Go, Golang, TUI, terminal, user interface, zero dependencies",
		"author": map[string]string{"@type": "Organization", "name": "BackendStack21", "url": "https://github.com/BackendStack21"},
	})
	if err != nil {
		return nil, err
	}
	font, err := os.ReadFile(filepath.Join(dir, "docs/fonts/space-grotesk.woff2"))
	if err != nil {
		return nil, err
	}
	var b, c bytes.Buffer
	_, rules, _ := strings.Cut(style, "}\n") // without the font
	err = template.Must(template.New("").Parse(card)).Execute(&c, map[string]any{
		"Font": base64.StdEncoding.EncodeToString(font), "Style": rules, "Preview": sections[0].Preview})
	if err != nil {
		return nil, err
	}
	funcs := template.FuncMap{"inc": func(n int) int { return n + 1 }, "num": func(n int) string {
		if n < 1000 {
			return strconv.Itoa(n)
		}
		return fmt.Sprintf("%d,%03d", n/1000, n%1000)
	}}
	err = template.Must(template.New("").Funcs(funcs).Parse(page)).Execute(&b, map[string]any{
		"Style": style, "Player": player, "Movies": strings.ReplaceAll(string(data), "</", `<\/`),
		"Monitor": sections[0], "Counter": sections[1], "Sections": sections[2:], "Rest": rest, "Source": src, "Bench": bench,
		"Link": source, "Site": site, "Title": "ktui: zero-dependency terminal UI (TUI) library for Go", "About": about, "LD": string(ld),
	})
	return map[string]string{
		"index.html": b.String(), "llms.txt": short, "llms-full.txt": long, "icon.svg": icon, "card.html": c.String(),
		"robots.txt":  "User-agent: *\nAllow: /\n\nSitemap: " + site + "sitemap.xml\n",
		"sitemap.xml": `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>` + site + "</loc></url></urlset>\n",
	}, err
}

// movie is a recorded session.
type movie struct {
	Frames []frame           `json:"f"`
	Start  map[string]string `json:"s,omitempty"` // rows of the beginning, where the poster differs

	rows []string // of the poster
	key  string
	sent int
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
	changed := func(from, to []string) map[string]string {
		c := map[string]string{}
		for y := range to {
			if from[y] != to[y] {
				c[strconv.Itoa(y)] = to[y]
			}
		}
		return c
	}
	p, n := show()
	first := rows(p)
	m.rows, m.sent = first, n
	last := first
	for i, s := range d.script {
		f := frame{Wait: int(s.after / time.Millisecond)}
		if s.do != nil {
			s.do()
		} else {
			d.handle(s.ev)
			f.Key = s.ev.Key.String()
		}
		p, n := show()
		f.Bytes = n
		now := rows(p)
		f.Rows = changed(last, now)
		last = now
		if i+1 == d.poster {
			m.rows, m.key, m.sent = now, f.Key, n
		}
		m.Frames = append(m.Frames, f)
	}
	m.Start = changed(m.rows, first)
	return m
}

func (m *movie) html(d demo) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<figure class="term" data-demo="%s" style="max-width:%dpx"><svg viewBox="-10 -10 %d %d" role="img" aria-label="%s"><g>`,
		d.id, d.w*cw+20, d.w*cw+20, d.h*ch+20, html.EscapeString("Recording of "+or(d.title, d.id)+". "+d.intro))
	for y, r := range m.rows {
		fmt.Fprintf(&b, `<g transform="translate(0 %d)">%s</g>`, y*ch, r)
	}
	b.WriteString("</g></svg>")
	if len(m.Frames) > 0 {
		fmt.Fprintf(&b, `<figcaption hidden><button type="button">Play</button><kbd>%s</kbd><span>%s sent</span></figcaption>`, html.EscapeString(m.key), plural(m.sent, "byte"))
	}
	return b.String() + "</figure>"
}

func plural(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return commas(strconv.Itoa(n)) + " " + what
}

// example returns the complete program in the README.
func example(name string) (string, error) {
	src, err := os.ReadFile(name)
	if err != nil {
		return "", err
	}
	_, s, ok := strings.Cut(string(src), "```go\npackage main\n")
	s, _, end := strings.Cut(s, "\n```")
	if !ok || !end {
		return "", fmt.Errorf("no program in %s", name)
	}
	return "package main\n" + s, nil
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
}

type file struct {
	Name, About string
	Lines       int
	Unsafe      []int  // line numbers
	Map         string // a picture with a stroke for every line
	kinds       []lineKind
}

type lineKind struct{ indent, width, kind int } // kind is 0 for code, 1 for a comment, 2 for unsafe

var abouts = map[string]string{
	"doc.go": "Package comment", "edit.go": "Input, TextArea, Viewport", "input.go": "Bytes from the terminal to events",
	"markdown.go": "Markdown", "list.go": "List, Picker, Table, Tree, FilePicker", "render.go": "Differences between frames to bytes",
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
		f.draw()
		c.Lines += n
		c.Unsafe += len(f.Unsafe)
		c.Files = append(c.Files, f)
	}
	c.Tests -= c.Tests % 1000 // so that not every change to them is one to the page
	sort.Strings(c.Fuzz)
	for i := range imports {
		c.Imports = append(c.Imports, i)
	}
	sort.Strings(c.Imports)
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

// draw makes a map with a stroke for every line, in columns.
func (f *file) draw() {
	const perCol, colW = 130, 40
	var paths [3]strings.Builder
	for i, k := range f.kinds {
		w := min(k.width, 80-k.indent) * 9 / 20
		if k.kind == 2 {
			w = max(w, 20)
		}
		if w > 0 {
			fmt.Fprintf(&paths[k.kind], "M%d %gh%d", i/perCol*colW+k.indent*9/20, float64(i%perCol)*1.6+1, w)
		}
	}
	w, h := (f.Lines-1)/perCol*colW+36, float64(min(f.Lines, perCol))*1.6+1
	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 %d %g" style="--w:%[1]dpx" aria-hidden="true">`, w, h)
	for i, class := range []string{"code", "comment", "unsafe"} {
		if paths[i].Len() > 0 {
			fmt.Fprintf(&b, `<path class="%s" d="%s"/>`, class, paths[i].String())
		}
	}
	f.Map = b.String() + "</svg>"
}

// numbers is the table of benchmark results in the README.
type numbers struct {
	About string
	Heads []string
	Rows  []row
	Times []scene
	Mods  scene // modules pulled in
}

type row struct {
	Kind  string // what is measured, on the first row of a group
	Span  int    // rows in the group
	What  string
	Cells []string
	Best  []bool
	rest  string // of the cell with the kind
}

type scene struct {
	What string
	Bars []bar
}

type bar struct {
	Name, Value string
	Percent     float64 // of the longest bar of all scenes
	Own         float64 // of the longest bar of this scene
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
	kind, first := "", 0
	for i, line := range strings.Split(table, "\n") {
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		switch i {
		case 0:
			for _, h := range cells[1:] {
				n.Heads = append(n.Heads, strings.Replace(h, "kTerminalUI", "ktui", 1))
			}
			continue
		case 1:
			continue
		}
		r := row{What: html.EscapeString(cells[0])}
		if strings.HasPrefix(r.What, "**") {
			kind, r.What, _ = strings.Cut(strings.TrimPrefix(r.What, "**"), "**")
			r.Kind, r.rest, r.What = capital(kind), r.What, strings.TrimLeft(r.What, " ,")
			first = len(n.Rows)
		}
		r.What = capital(strings.TrimPrefix(r.What, "when "))
		if r.Kind == "" {
			n.Rows[first].Span++
		} else {
			r.Span = 1
		}
		sc := scene{What: r.What}
		for j, c := range cells[1:] {
			v := strings.Trim(c, "*")
			r.Cells, r.Best = append(r.Cells, commas(v)), append(r.Best, v != c)
			if kind == "time" || kind == "modules" {
				x, err := strconv.ParseFloat(strings.TrimSuffix(v, " µs"), 64)
				if err != nil {
					return nil, err
				}
				if kind == "time" {
					most = max(most, x)
				}
				sc.Bars = append(sc.Bars, bar{n.Heads[j], commas(v), x, x})
			}
		}
		switch kind {
		case "time":
			n.Times = append(n.Times, sc)
		case "modules":
			n.Mods = sc
		}
		n.Rows = append(n.Rows, r)
	}
	if n.Mods.Bars == nil || n.Mods.Bars[0].Own != 0 || len(n.Times) < 3 {
		return nil, fmt.Errorf("the numbers in %s do not support the headline", name)
	}
	for _, s := range append(n.Times, n.Mods) {
		own := 0.0
		for _, b := range s.Bars {
			own = max(own, b.Own)
		}
		for i := range s.Bars {
			s.Bars[i].Percent *= 100 / most
			s.Bars[i].Own *= 100 / own
		}
	}
	for i := range n.Rows {
		if r := &n.Rows[i]; r.Span == 1 { // needs no heading
			r.What = "<b>" + r.Kind + "</b>" + r.rest
		}
	}
	return n, nil
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

var thousands = regexp.MustCompile(`\b(\d{1,3})(\d{3})\b`)

// commas writes 1240 µs as 1,240 µs, as the rest of the page does.
func commas(s string) string { return thousands.ReplaceAllString(s, "$1,$2") }
