# kTerminalUI

A small, fast terminal UI library for Go. No dependencies, no cgo. Linux and macOS.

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

**Widgets** hold interface state only and get the data when they draw, so there is
nothing to synchronise: `List`, `Table` and `Input`, plus the `Box`, `Text`, `Gauge`
and `Spark` methods of a view. Lists of millions of rows are fine, as only visible
ones are drawn.

**Goroutines** report back with `t.Post(data)`, which arrives as an `EventUser`.
Set `Options.Tick` for animation.

**Other programs** can borrow the terminal: `t.Pause(func() { /* run $EDITOR */ })`,
and `t.Suspend()` does what Ctrl+Z should.

**Tests** need no terminal: draw on `ktui.NewScreen(w, h).View()` and compare
`String()`.

[`examples/demo`](examples/demo/main.go) uses all of it.

## Numbers

A 120x40 frame of 480 coloured fields, redrawn from scratch each time, on a 2.1 GHz
Xeon with Go 1.27. *Sparse* changes one number per frame, *scroll* moves every row up.

| | kTerminalUI | tcell 3.6 | Bubble Tea 2.4 |
|---|--:|--:|--:|
| sparse, time per frame | **16 µs** | 321 µs | 529 µs |
| scroll, time per frame | **36 µs** | 4114 µs | 1781 µs |
| sparse, allocations | **0** | 1763 | 5390 |
| scroll, allocations | **0** | 57970 | 18011 |
| sparse, bytes sent | **25** | 77 | 28 |
| scroll, bytes sent | 666 | 15917 | **663** |
| hello world, stripped | **1.4 MB** | 3.0 MB | 4.2 MB |
| modules pulled in | **0** | 8 | 17 |

An empty Go program is 1.2 MB. Bubble Tea is measured at its renderer, fed with
hand-written escape sequences; Lip Gloss would add to that. Both libraries also do
things that this one does not. Run it yourself: `cd bench && go test -bench .`

How: cells are 16 bytes without pointers, so frames are cleared and compared with the
runtime's vectorised `memclr` and `memequal`. A frame goes out in a single write of a
reused buffer. Moved rows are found and scrolled by the terminal. Input, timers,
signals and posts all wait in one `select(2)`, without a goroutine per source.

## Details

- Keys including modifiers via the kitty protocol where supported, mouse, bracketed
  paste, resize. Input that arrives in pieces is put back together.
- Wide characters, combining marks and emoji sequences (Unicode 17).
- 24-bit colour, reduced to 256, 16 or none as `COLORTERM`, `TERM` and `NO_COLOR` say.
- Flicker-free on terminals with synchronized output.
- The terminal is restored on return, on panics in the two functions, and on SIGINT,
  SIGTERM and SIGHUP. A panic in another goroutine cannot be caught.
- Printing untrusted text is safe: control characters never reach the terminal.

The renderer is tested against an emulator and against tmux with random frames, and
the renderer, input decoder and widgets are fuzzed. See `go test -list .`

Not included: Windows, inline (non-full-screen) mode, multi-line editing, right-to-left
text. A terminal that draws an emoji sequence wider than two columns may show remains
next to it until that part is redrawn.
