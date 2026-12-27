# kTerminalUI

A small, fast, **zero-dependency** terminal UI library for Go: the standard library and
nothing else, no cgo. Linux and macOS. See every widget and its API at
[ktui.21no.de](https://ktui.21no.de).

```
╭─ cpu0 ────────────────╮╭─ cpu1 ────────────────╮
│ ▁▁▂▃▅▅▅▇▅▅▇▇▇▅▄▆▇▅▄▃▃▄││ ▁▂▅▃▅▇▆▇▇▅▆▆▅▃▄▁▁▂    │
│███████████████▏    83%││████████▌           47%│
╰───────────────────────╯╰───────────────────────╯
╭─ processes 63/500 ─────────────────────────────╮
│/ 東京                                          │
│   PID COMMAND             CPU% LOAD        MEM │
│   121 東京サーバ          10.7 ███▎     178 MB┃│
│   177 東京サーバ          29.1 ████████ 576 MB││
╰────────────────────────────────────────────────╯
```

```sh
go get github.com/BackendStack21/kTerminalUI
go run github.com/BackendStack21/kTerminalUI/examples/demo@latest
```

## Use

A program is two functions: one draws the whole screen from the current state, the
other changes the state when something happens.

```go
package main

import (
	"log"
	"strconv"

	ktui "github.com/BackendStack21/kTerminalUI"
)

func main() {
	t, err := ktui.Open(ktui.Options{})
	if err != nil {
		log.Fatal(err)
	}
	n := 0
	err = t.Run(func(v ktui.View) {
		in := v.Center(30, 3).Box(ktui.Rounded, ktui.Style{Fg: ktui.Cyan}, "counter")
		in.PrintCenter(0, ktui.Style{Attr: ktui.Bold}, strconv.Itoa(n))
	}, func(ev ktui.Event) bool {
		switch ev.Key {
		case ktui.KeyUp:
			n++
		case ktui.KeyDown:
			n--
		case 'q', ktui.Ctrl | 'c':
			return false
		}
		return true
	})
	if err != nil {
		log.Fatal(err)
	}
}
```

**Layout** is cutting strips off a view. There is no layout engine to learn.

```go
header  := v.CutTop(1)
sidebar := v.CutLeft(24)
left, right := v.Col(0, 2), v.Col(1, 2) // of what remains
```

**Styles** are plain structs. `v.Paint(style)` fills a view and makes the style the
default for everything drawn on it.

**Widgets** hold interface state only and get the data when they draw, so there is no
second copy of it to keep up to date. Lists of millions of rows are fine, as only
visible ones are drawn. There is one for every component of
[Bubbles](https://github.com/charmbracelet/bubbles), if not with every option:

| Bubbles | here | |
|---|---|---|
| cursor | `Screen.Cursor` | the terminal's own, in seven shapes |
| filepicker | `FilePicker` | |
| help, key | `Help`, `Binding` | |
| list | `List`, `Picker` | plain, or with a title and fuzzy filter |
| paginator | `Pager` | |
| progress | `Progress`, `View.Gauge` | gradient, animation |
| spinner | `Spinner` | the same twelve presets |
| stopwatch, timer | `Stopwatch`, `Timer` | |
| table | `Table` | |
| textarea | `TextArea` | with selection |
| textinput | `Input` | suggestions, validation, masking |
| tree | `Tree` | |
| viewport | `Viewport` | wrapping, line numbers, styled spans, search marks |

`Markdown` does what [Glamour](https://github.com/charmbracelet/glamour) is for, and scrolls:
headings, lists, quotes, code, tables, links and emphasis, none of it trusted.
`Box`, `Text`, `Spark` and `Scrollbar` are methods of a view.

**Goroutines** report back with `t.Post(data)`, which arrives as an `EventUser`.
Set `Options.Tick` for animation.

**Other programs** can borrow the terminal: `t.Pause(func() { /* run $EDITOR */ })`,
and `t.Suspend()` does what Ctrl+Z should.

**Tests** need no terminal: draw on `ktui.NewScreen(w, h).View()` and compare
`String()`.

[`examples/demo`](examples/demo/main.go) is a small process monitor,
[`examples/gallery`](examples/gallery/main.go) shows every widget.

## Numbers

A 120x40 frame of 480 coloured fields, redrawn from scratch each time, on a 2.1 GHz
Xeon with Go 1.27. Times are the fastest of fourteen runs, since other programs slowed
down some of them by half. The rest hardly varies, other than what Bubble Tea sends when
rows move, by a few percent.

| | kTerminalUI | tcell 3.6 | Bubble Tea 2.4 |
|---|--:|--:|--:|
| **time** when one number changes | **16 µs** | 156 µs | 139 µs |
| when every row moves up | **22 µs** | 1142 µs | 592 µs |
| when everything changes | **74 µs** | 1167 µs | 1115 µs |
| the same with non-ASCII text | **227 µs** | 1473 µs | 1809 µs |
| **allocations** when one number changes | **0** | 14 | 1099 |
| when everything changes | **0** | 19810 | 7453 |
| **bytes sent** when one number changes | **25** | 77 | 28 |
| when every row moves up | 665 | 15917 | **643** |
| the same below two rows of statistics | 710 | 15165 | **703** |
| when everything changes | **14226** | 15909 | 14392 |
| **hello world**, stripped | **1.6 MB** | 3.0 MB | 4.2 MB |
| **modules** pulled in | **0** | 8 | 17 |

An empty Go program is 1.2 MB. Bubble Tea is measured at its renderer, fed with
hand-written escape sequences; Lip Gloss would add to that. Both libraries also do
things that this one does not. Run it yourself: `cd bench && go test -bench .`

How: cells are 16 bytes without pointers, so frames are cleared and compared with the
runtime's vectorised `memclr` and `memequal`. A frame goes out in a single write of a
reused buffer. Moved rows are found and scrolled by the terminal. Input, timers,
signals and posts all wake up one `select(2)`; there is a single extra goroutine, for
signals.

## Details

- Keys including modifiers via the kitty protocol where supported, mouse, bracketed
  paste, resize. Input that arrives in pieces is put back together.
- Wide characters, combining marks and emoji sequences (Unicode 17).
- 24-bit colour, reduced to 256, 16 or none as `COLORTERM`, `TERM` and `NO_COLOR` say.
- Flicker-free on terminals with synchronized output.
- The terminal is restored on return, on panics in the two functions, and on SIGINT,
  SIGTERM and SIGHUP. A panic in another goroutine cannot be caught, and `os.Exit` or
  `log.Fatal` skip it: call `Close` before them.
- Printing untrusted text is safe: control characters, and those that change the
  direction of text, never reach the terminal. Nor can marks and joiners affect what is
  drawn next to them. A tab becomes four spaces, and half of a flag becomes �.
- A hostile terminal, such as the client of a program that is served by ssh, cannot
  crash it or take its memory with a huge window or an endless paste. What it can do is
  type, also by ending a paste early: a paste is no proof that nobody pressed Enter.
  Set `Limit` on text fields and on the filter of a `Picker` for people you do not trust.

## Tests

- Random frames are compared cell by cell with a strict terminal emulator, one variant
  of which disagrees about the width of emoji, and with tmux.
- `Fuzz*Contract` checks the promises in the documentation, taken literally. Other
  fuzz targets compare the editor with a naive model, and the renderer with the emulator.
- Terminal handling runs on real pseudo-terminals, on Linux and macOS.

Not included: Windows, inline (non-full-screen) mode, right-to-left text, and escape
sequences in text (use styles). A terminal that draws an emoji sequence wider than two
columns may show remains next to it until that part is redrawn. Right before a flag, an
emoji may be shown without its colour or skin tone, since some terminals would mix up
the two.

## For coding agents

[ktui.21no.de/llms.txt](https://ktui.21no.de/llms.txt) says what they tend to get
wrong, and [llms-full.txt](https://ktui.21no.de/llms-full.txt) is the API with code for
every component. Both are generated from the source.

## License

[MIT](LICENSE). The page in `docs` is made by `go run ./internal/site`.
