# Maintaining ktui

For people and coding agents who change this repository. To write a program *with* the
library, read [docs/llms.txt](docs/llms.txt) instead.

## What must stay true

These are the reasons for the project to exist. A change that breaks one is wrong, however
useful it is otherwise.

1. **No dependencies.** `go.mod` has no `require`, there is no cgo and no `go.sum`. That
   goes for tests, too. `bench/` is a module of its own, because it needs the libraries
   that it compares with. CI checks this.
2. **Small enough to read.** Some 6,100 lines without tests. Before adding code, look for
   what can be removed or done by the caller. An option has to earn its place.
3. **Any string is safe to print.** Text is untrusted: no control character, no mark that
   changes its direction, and no width that the terminal sees differently may damage the
   screen. Text gets to the screen only through `next` in `text.go`, or `single` in
   `view.go` for lone characters.
4. **No allocations per frame**, other than for the names of keys in `Help`, and no work for what did not change or is not visible.
5. **The terminal is given back**, whatever happens.
6. **Go 1.21**, Linux and macOS. Newer functions of the standard library are out.
7. **What the documentation says is literally true.** The `Fuzz*Contract` tests take it
   at its word. If the code is right and the comment is not, change the comment.

## Where things are

| | |
|---|---|
| `term.go`, `term_linux.go`, `term_darwin.go` | raw mode, signals, the event loop, `Pause`. All waiting happens in one `select` |
| `input.go` | bytes to events |
| `text.go` | widths, clusters, wrapping, making text harmless |
| `view.go` | layout and drawing on a clipped rectangle |
| `screen.go` | cells, the two buffers, the table of clusters |
| `render.go` | the difference between two frames as escape sequences |
| `edit.go`, `markdown.go`, `list.go`, `widgets.go` | the components |
| `examples/` | `hello`, `demo`, and `gallery`, which has to show every component |
| `internal/site/` | the generator of everything in `docs/` |
| `bench/` | comparison with other libraries, and tests against tmux |

## Before each commit

```sh
gofmt -l . bench            # prints nothing
go vet ./... && go test ./...
go run ./internal/site      # after any change to the library, its comments, or the README
(cd bench && go test ./...) # needs tmux, or else skips what matters
```

Also, depending on what changed:

```sh
go test -race ./...
GOTOOLCHAIN=go1.21.13 go test .
go test -run '^$' -fuzz '^FuzzScreen$' -fuzztime 60s -fuzzminimizetime 100x .
(cd bench && go test -run '^$' -bench KTerminalUI .)
```

| Changed | Fuzz at least |
|---|---|
| `render.go`, `screen.go` | `FuzzScreen`, and run the tests in `bench` ten times |
| `text.go`, `view.go` | `FuzzPrint`, `FuzzWrap`, `FuzzTextContract`, `FuzzViewContract` |
| `markdown.go` | `FuzzMarkdownContract`, and `N=50000 go test -run Markdown` in `bench` |
| `input.go` | `FuzzDecoder`, `FuzzKeyContract` |
| `term.go` | `FuzzTermContract` |
| a component | `FuzzWidgets`, `FuzzWidgetContract`, and its `FuzzModel...` |

CI runs all of them. When it finds something, the log ends with the input: save it as
`testdata/fuzz/<target>/<name>` to reproduce it.

## Fixing a bug

1. Write the test first, and see it fail for the right reason. Regressions go to
   `review_test.go`.
2. Ask why nothing found it before. If a fuzz target or the emulator in `screen_test.go`
   could have but is too kind, make it stricter. That is worth more than the fix.
3. A test that disagrees with the library may be the one that is wrong. Decide by the
   documentation and by what other programs do, not by what is easier to change.
4. Fixes cause bugs. Most of those that later reviews found were in earlier fixes, so
   review them with the same distrust.

Never weaken, skip or delete a test in order to get to green.

## Traps

- **Terminals disagree about widths.** After anything that is not `settled` the renderer
  assumes nothing about where the cursor is and draws the next cells again. When in doubt
  leave a character out of `settled` and `known`: it costs a few bytes, not a broken screen.
- **Auto-wrap is off**, except for a moment for marks in the last column. Anything of
  uncertain width there scrolls the screen without the renderer knowing.
- **Terminals join characters across cells.** tmux adds marks, joiners, flags and skin tones
  to whatever is before them, even after the cursor was moved, and tmux 3.4 has room for
  21 bytes per cell. So text must not end in a joiner, and halves of things become U+FFFD.
  `TestHostileText` in `bench` is what finds such things: run it dozens of times, with tmux 3.4
  as well as the latest, and with the C library of the latest Ubuntu, from which tmux takes
  the widths. It prints a seed, which `SEED=... go test -run HostileText` repeats.
- **Cluster ids are only valid until the table is compacted.** Whatever keeps cells
  must be cleared or renumbered.
- **Esc is ambiguous.** It may be a key, Alt, or the beginning of a sequence that arrives in
  pieces. `next(final)` says whether more is to come; time decides that in `term.go`.
- **The peer may be hostile.** A window size, a coordinate, a reply or a paste is input
  from outside like any other: bound it.
- **Go 1.21 knows Unicode 15.0 only.** Characters in tests have to be older than that.
- **macOS** waits for the terminal to take all output before a process can exit, and its
  pseudo-terminals have small buffers. Tests that pass on Linux may hang there.
- `Print` has a fast path for ASCII, and `equal` compares cells as bytes, so a `cell` must
  not have padding. Measure before and after touching them.

## Adding or changing a component

Ask first whether a function on a `View` would do. If it has to be one:

- It is a struct that is useful as its zero value, with `Draw(v View, ...)` and
  `Handle(ev Event) bool`, which reports whether the event was used.
- It keeps the state of the interface only. The data comes with `Draw`.
- It copes with a view of any size including 0, data that shrank since the last frame, and
  fields that the program set to nonsense.
- Leave to the program what it may want for itself, such as Enter, Esc and Tab.

Then add it to all of these. Tests fail for some of them if you forget:

- [ ] `FuzzWidgets` and `FuzzWidgetContract`, and a model in `model_test.go` if it has a cursor
- [ ] the list of targets in `.github/workflows`, if it has a fuzz target of its own that is not a `FuzzModel...`
- [ ] a tab in `examples/gallery`
- [ ] the list of widgets in `README.md`
- [ ] a demo in `internal/site/demos.go`, which is its preview and its example code
- [ ] a hint in `internal/site/llms.go`: what one would get wrong after reading only the signatures
- [ ] "sixteen" in `page.html`, `card.html` and wherever else `grep -rn -i sixteen` finds it

Exported names are a promise. Do not rename or remove any without saying so in the commit.

## The landing page

`docs/` is published by Cloudflare as it is, without a build, at
[ktui.21no.de](https://ktui.21no.de). **Do not edit `index.html`, `llms.txt`,
`llms-full.txt`, `sitemap.xml`, `robots.txt` or `icon.svg` there.** They are written by `go run ./internal/site`, and `TestUpToDate` fails if they are stale.

| To change | Edit |
|---|---|
| text and structure, metadata for search and social media | `internal/site/page.html`, `main.go` |
| looks | `internal/site/style.css` |
| a preview and the code next to it | `internal/site/demos.go`, between `show` and `end` |
| the reference | the comments in the library |
| the numbers | the table in `README.md`, after measuring again |
| what is said about a source file | `abouts` in `internal/site`, required for each file |
| hints for coding agents | `internal/site/llms.go` |
| the card and icon | `internal/site/card.html`, then the command below |

```sh
go run ./internal/site -card | node internal/site/card.js   # needs Playwright
```

- Previews are recordings of the real components, not drawings. Keep it that way.
- Space Grotesk is the only typeface, for code as well. It is not monospaced, so do not align
  anything with blanks; terminals are drawn cell by cell as SVG.
- Nothing is loaded from other hosts, and it reads fine without JavaScript.
- Every claim can be checked in the repository. Numbers come from the source or the README
  table, never from the text of the page.
- Look at it before you push: wide and narrow (390 px), light and dark, and with reduced motion.
  Nothing may scroll sideways.
- Everything in `docs/` is public, so nothing else belongs there.

## Measuring

Compare the old and the new version in turns on an idle machine, and take the fastest of
several runs. Publish a number only if `cd bench && go test -bench .` reproduces it, state
where others are better, and update all of a table at once.

## Unicode

`wideRunes` in `text.go` comes from `EastAsianWidth.txt`; the comment there says of which
version. Marks and format characters come from the `unicode` package and so from the version
of Go. After an update add new marks to those that `known` in `render.go` excludes, since
terminals take years to learn them.

## Style

- Plain sentences. Comments say why, or what is not obvious, not what the next line does.
- Short names in small scopes, no getters, no interfaces with one implementation, no
  options for what a caller can do in a line.
- Commits: what changed for the user in the first line, why below it. No generated files
  without the source that they come from.
- CI actions are pinned to a commit. To update one, change the hash and the comment.
