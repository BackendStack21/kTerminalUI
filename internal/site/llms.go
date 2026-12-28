package main

import (
	"fmt"
	"go/ast"
	"go/doc"
	"regexp"
	"strings"
)

// What coding agents get wrong, or cannot see from the signatures. There has to be one
// for every component.
var hints = map[string]string{
	"input":      "Give keys to `Handle` first; it returns false for Enter and Esc, which are yours. Set the text with `Set`, not by assigning `Text`, if `Check` or `Limit` matter. `Mask: '•'` for passwords.",
	"textarea":   "Read the result from `Text`. `Handle` leaves Esc and Tab to you, but uses Enter. To copy: `t.Copy(ta.Selected())`.",
	"viewport":   "The text is an argument of `Draw`, not a field. Escape sequences in it are not interpreted: use `Style` for lines and `Spans` for parts of lines. `Follow` is for logs.",
	"markdown":   "Embeds `Viewport`, so scrolling, `Follow`, `Highlight` and `Handle` are there. `Draw` takes the source, which may grow with every frame, such as the answer of a language model: set `Follow`. Positions for `Highlight` are those in `Shown()`, not in the source. Code is not coloured by language.",
	"list":       "Pass the number of rows and a function that draws row i on the view that it gets, always at y = 0. `Cursor` is the selected row. There is no slice of items to keep in sync.",
	"picker":     "The only widget that is told about its data: call `Update` before the first `Draw` and after every change of the items. `Index()` is the item under the cursor in your order, not that of the matches, or -1. Do not treat letters as commands while `Typing`.",
	"table":      "Embeds `List`, so `Cursor`, `Sel` and `Handle` are there. Cells are views: draw a `Gauge` or `Spark` in one if you like. `Right` aligns the title only; use `PrintRight` in the cell.",
	"tree":       "Keep the same `*Node` pointers between frames, since the cursor and `Open` belong to them. A node without `Kids` cannot be opened, so to load them lazily give it a placeholder, and replace that once `Open` is true after `Handle`.",
	"filepicker": "After `Handle`, look at `Picked` and set it to \"\" again. `Ext` includes the dot. `Path()` is the entry under the cursor.",
	"progress":   "The fraction, from 0 to 1, is an argument of `Draw`. `Smooth` needs `Options.Tick`.",
	"gauge":      "Methods of `View`: cut the view to the size that you want first. `Spark` takes all data and shows the most recent of it.",
	"spinner":    "Not a widget with state: print `ktui.SpinDot.Frame(time.Now())` when you draw. It moves only if `Options.Tick` is set.",
	"stopwatch":  "They send no events. Set `Options.Tick`, draw `Elapsed()` or `Left()`, and check `Done()` when an `EventTick` arrives.",
	"pager":      "Call `Bounds(n)` before `Draw`: it returns the range of items to show.",
	"help":       "Test keys with `Binding.Is(ev)`, so that the help cannot disagree with what the keys do.",
	"view":       "The Cut methods change the view that they are called on and return the strip that was cut. `Box` returns the inside. Coordinates are relative to the view and everything is clipped. Do not keep views between frames.",
}

const rules = `- Import it as ktui: ` + "`import ktui \"" + module + "\"`" + `. It needs Go 1.21 and Linux or macOS. There is nothing else to install; do not add other modules for styling or components.
- It is immediate mode, not the Elm architecture of Bubble Tea: no Model, no Init, Update or View methods, no messages, no commands. ` + "`t.Run(draw, handle)`" + ` takes two functions. draw paints the whole screen from your variables each time, handle changes the variables and returns false to quit.
- Widgets are plain structs whose zero value works. Keep them in variables outside of draw, call their Draw in draw and their Handle in handle. Handle reports whether it used the event, so chain them: ` + "`return input.Handle(ev) || list.Handle(ev) || true`" + `.
- You decide which widget has the focus: pass events to that one only, and true as the focus argument of its Draw.
- Ctrl+C does not end the program by itself. Return false for ` + "`ktui.Ctrl | 'c'`" + `.
- Compare keys with ` + "`ev.Key`" + `: 'q', ktui.KeyEnter, ktui.Ctrl | 's', ktui.Shift | ktui.KeyTab. It is zero for other kinds of events, so there is no need to check ev.Kind first.
- Pasted text comes as an EventPaste, not as keys. The text widgets handle it. If you do so yourself, append ev.Text: more than 16 MB come in parts.
- All drawing and handling happens on one goroutine. From other goroutines call only ` + "`t.Post(data)`" + `, which arrives as an EventUser with ev.Data. Never block in handle: start a goroutine and post the result.
- Animation and clocks need ` + "`ktui.Options{Tick: 100 * time.Millisecond}`" + `, the mouse needs ` + "`Mouse: true`" + `.
- Colours and attributes go in a ` + "`ktui.Style{Fg: ktui.Cyan, Attr: ktui.Bold}`" + `, never as escape sequences in strings, which are made harmless. ` + "`v.Paint(style)`" + ` returns a view on which that style is the default.
- Measure text with ` + "`ktui.Width(s)`" + `, not len(s).
- Do not write to standard output or log to the terminal while it runs. To run another program use ` + "`t.Pause(func() { ... })`" + `.
- Test without a terminal: ` + "`s := ktui.NewScreen(40, 10); draw(s.View()); s.String()`" + `. Call handle with ` + "`ktui.Event{Kind: ktui.EventKey, Key: 'x'}`" + `.
`

// part is a component or a group of the reference.
type part struct {
	id, title, intro, code string
	names                  []string // of types
}

// llms returns the short and the long guide for coding agents. See llmstxt.org.
func (a *api) llms(program string, components []part, lines string) (short, long string, err error) {
	var b strings.Builder
	fmt.Fprintf(&b, `# kTerminalUI

> A terminal UI (TUI) library for Go with zero dependencies: %d components for full-screen programs on Linux and macOS, in %s lines. The module is %s, the package is ktui.

Install: `+"`go get %[3]s`"+`

What to know before writing code with it:

%s
A complete program:

`+"```go\n%s\n```\n\n", len(components), lines, module, rules, program)
	head := b.String()

	b.WriteString("## Components\n\n")
	for _, c := range components {
		h := hints[c.id]
		if h == "" {
			return "", "", fmt.Errorf("no hint for agents about %s", c.id)
		}
		fmt.Fprintf(&b, "- [%s](%s#c-%s): %s %s\n", c.title, site, c.id, c.intro, h)
	}
	fmt.Fprintf(&b, `
## Demos

- [hello](%[1]sexamples/hello/main.go): the smallest useful program
- [gallery](%[1]sexamples/gallery/main.go): every component in a program with tabs. Look here for how to combine them, move the focus and switch pages. Run it with `+"`go run %[2]s/examples/gallery@latest`"+`
- [demo](%[1]sexamples/demo/main.go): a process monitor with charts, a table with a filter, mouse, ticks, and an editor started with Pause. Run it with `+"`go run %[2]s/examples/demo@latest`"+`
- [previews](%[1]sinternal/site/demos.go): the code of the previews on the website, one function per component

## Docs

- [All of the API, and code for each component](%[3]sllms-full.txt): signatures and comments as plain text. Read this before writing code
- [README](%[1]sREADME.md): overview, comparison with Bubbles, benchmarks, limits
- [Website](%[3]s): the same with previews

## Optional

- [Source of the widgets for text](%[1]sedit.go)
- [Source of the lists](%[1]slist.go)
- [Source of the event loop](%[1]sterm.go)
`, source, module, site)
	short = b.String()

	b.Reset()
	b.WriteString(head)
	b.WriteString("In the examples below, `dim`, `bold` and `field` are styles like `ktui.Style{Attr: ktui.Dim}`, and `draw` is what `t.Run` takes. `handle` reports whether the event was used. Do not pass it to `t.Run`, where false means to quit: resizing the window would end the program. Call it from a function that returns true instead.\n")
	seen := map[string]bool{}
	for _, c := range components {
		fmt.Fprintf(&b, "\n## %s\n\n%s\n\n%s\n\n```go\n%s\n```\n", c.title, c.intro, hints[c.id], c.code)
		for _, n := range c.names {
			seen[n] = true
			a.plain(&b, n)
		}
	}
	b.WriteString("\n## Everything else\n")
	for _, n := range []string{"Term", "Options", "Event", "EventKind", "Key", "Style", "Color", "Attr", "Screen"} {
		seen[n] = true
		a.plain(&b, n)
	}
	for _, t := range a.pkg.Types {
		if !seen[t.Name] {
			a.plain(&b, t.Name)
		}
	}
	for _, v := range a.pkg.Vars {
		fmt.Fprintf(&b, "\n```go\n%s\n```\n\n%s", a.print(v.Decl), a.markdown(v.Doc))
	}
	for _, f := range a.pkg.Funcs {
		a.plainFunc(&b, f)
	}
	return short, b.String(), nil
}

// plain documents a type as Markdown.
func (a *api) plain(b *strings.Builder, name string) {
	for _, t := range a.pkg.Types {
		if t.Name != name {
			continue
		}
		fmt.Fprintf(b, "\n### type %s\n\n%s\n```go\n%s\n```\n", name, a.markdown(t.Doc), a.print(t.Decl))
		for _, v := range append(append([]*doc.Value{}, t.Consts...), t.Vars...) {
			fmt.Fprintf(b, "\n```go\n%s\n```\n", a.print(v.Decl))
		}
		for _, f := range append(append([]*doc.Func{}, t.Funcs...), t.Methods...) {
			a.plainFunc(b, f)
		}
	}
}

func (a *api) plainFunc(b *strings.Builder, f *doc.Func) {
	d := ast.FuncDecl{Recv: f.Decl.Recv, Name: f.Decl.Name, Type: f.Decl.Type}
	fmt.Fprintf(b, "\n`%s`\n\n%s", a.print(&d), a.markdown(f.Doc))
}

var (
	link    = regexp.MustCompile(`\\\[([\w.]+)\]`)
	escaped = regexp.MustCompile("\\\\([\\\\`*_<>\\[#])")
)

func (a *api) markdown(s string) string {
	p := a.pkg.Parser()
	p.LookupSym = func(string, string) bool { return false } // nothing to link to
	p.LookupPackage = func(string) (string, bool) { return "", false }
	lines := strings.Split(string(a.pkg.Printer().Markdown(p.Parse(s))), "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, "\t") { // in code nothing is escaped
			lines[i] = escaped.ReplaceAllString(link.ReplaceAllString(l, "$1"), "$1")
		}
	}
	return strings.Join(lines, "\n")
}
