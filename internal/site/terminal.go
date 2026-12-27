package main

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"

	ktui "github.com/BackendStack21/kTerminalUI"
)

// The size of a cell in the previews.
const cw, ch = 10, 20

// pic is what a terminal shows.
type pic struct {
	w, h   int
	cells  []glyph // the text of the second half of a wide character is ""
	cx, cy int     // cursor, cy is -1 if it is hidden
}

type glyph struct {
	text   string
	fg, bg string // "" is the default, a number an ANSI colour, or #rrggbb
	attr   [10]bool
}

// play interprets the first frame that a screen renders. It panics if there is
// anything in it that it does not know, which the test would notice.
func play(w, h int, out string) *pic {
	p := &pic{w: w, h: h, cells: make([]glyph, w*h), cy: -1}
	for i := range p.cells {
		p.cells[i].text = " "
	}
	x, y, pen, shown := 0, 0, glyph{}, true
	for out != "" {
		if strings.HasPrefix(out, "\x1b[") {
			i := 2
			for out[i] < 0x40 {
				i++
			}
			params, final := out[2:i], out[i]
			out = out[i+1:]
			var n []int
			for _, f := range strings.Split(strings.TrimPrefix(params, "?"), ";") {
				v, _ := strconv.Atoi(f)
				n = append(n, v)
			}
			switch {
			case params == "?25":
				shown = final == 'h'
			case params == "?2026", params == "?7", final == 'J', final == 'K', final == 'X': // all is blank to begin with
			case final == 'H':
				y, x = max(n[0], 1)-1, 0
				if len(n) > 1 {
					x = max(n[1], 1) - 1
				}
			case final == 'C':
				x += max(n[0], 1)
			case final == 'm':
				pen.sgr(n)
			default:
				panic(fmt.Sprintf("unknown sequence %q %c", params, final))
			}
			continue
		}
		r, n := utf8.DecodeRuneInString(out)
		out = out[n:]
		switch r {
		case '\r':
			x = 0
			continue
		case '\n':
			y++
			continue
		}
		g := pen
		g.text = string(r)
		wide := ktui.RuneWidth(r)
		if wide == 0 {
			p.cells[y*w+x-1].text += string(r)
			continue
		}
		p.cells[y*w+x] = g
		if x++; wide == 2 {
			g.text = ""
			p.cells[y*w+x] = g
			x++
		}
	}
	if shown {
		p.cx, p.cy = x, y
	}
	return p
}

func (g *glyph) sgr(n []int) {
	for i := 0; i < len(n); i++ {
		c, v := &g.fg, n[i]
		if v >= 40 && v < 50 || v >= 100 {
			c, v = &g.bg, v-10
		}
		switch {
		case v == 0:
			*g = glyph{}
		case v < 10:
			g.attr[v] = true
		case v == 39:
			*c = ""
		case v == 38 && n[i+1] == 2:
			*c = fmt.Sprintf("#%02x%02x%02x", n[i+2], n[i+3], n[i+4])
			i += 4
		case v == 38:
			*c = xterm(n[i+2])
			i += 2
		case v >= 90:
			*c = strconv.Itoa(v - 90 + 8)
		default:
			*c = strconv.Itoa(v - 30)
		}
	}
}

// xterm returns a colour of the 256-colour palette.
func xterm(i int) string {
	if i < 16 {
		return strconv.Itoa(i)
	}
	if i >= 232 {
		v := 8 + 10*(i-232)
		return fmt.Sprintf("#%02x%02x%02x", v, v, v)
	}
	level := func(v int) int {
		if v == 0 {
			return 0
		}
		return 55 + 40*v
	}
	i -= 16
	return fmt.Sprintf("#%02x%02x%02x", level(i/36), level(i/6%6), level(i%6))
}

func or(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

// paint returns the attribute that fills something in a colour.
func paint(c string) string {
	switch {
	case c == "":
		return ""
	case c[0] == '#':
		return ` fill="` + c + `"`
	}
	return ` class="c` + c + `"`
}

// row draws row y as SVG. Characters are centred in their cells, so that it does not
// take a monospaced font, and lines and blocks are drawn without any font.
func (p *pic) row(y int) string {
	var back, shapes, over strings.Builder
	blocks := map[string]*strings.Builder{}
	var fills []string
	type run struct{ xs, text strings.Builder }
	runs, order := map[string]*run{}, []string{}
	cells := p.cells[y*p.w : (y+1)*p.w]
	fgs, bgs := make([]string, p.w), make([]string, p.w)
	for x, g := range cells {
		fgs[x], bgs[x] = g.fg, g.bg
		if g.attr[7] {
			fgs[x], bgs[x] = or(g.bg, "bg"), or(g.fg, "fg")
		}
	}
	for x, n := 0, 1; x < p.w; x, n = x+n, 1 {
		for x+n < p.w && bgs[x+n] == bgs[x] {
			n++
		}
		if bgs[x] != "" {
			fmt.Fprintf(&back, `<rect x="%d" width="%d" height="%d"%s/>`, x*cw, n*cw, ch, paint(bgs[x]))
		}
	}
	for x := 0; x < p.w; x++ {
		g, fill := cells[x], paint(fgs[x])
		if g.attr[2] {
			fill += ` opacity=".66"`
		}
		wide := 1
		if x+1 < p.w && cells[x+1].text == "" {
			wide = 2
		}
		if g.text != "" && (g.attr[4] || g.attr[9]) {
			at := 17
			if g.attr[9] {
				at = 11
			}
			fmt.Fprintf(&over, `<rect x="%d" y="%d" width="%d" height="1"%s/>`, x*cw, at, wide*cw, fill)
		}
		r, _ := utf8.DecodeRuneInString(g.text)
		if g.text == "" || g.text == " " {
			continue
		}
		if r >= '▁' && r <= '▏' { // in one path, and a little too large, so that there are no seams
			if blocks[fill] == nil {
				blocks[fill] = &strings.Builder{}
				fills = append(fills, fill)
			}
			top, w := 0.0, float64(cw)+.4
			if r < '█' {
				top = ch - float64(r-'▁'+1)*ch/8
			} else if r > '█' {
				w = float64('█'+8-r) * cw / 8
			}
			n := 1
			for w > cw && x+n < p.w && cells[x+n] == g {
				n++
			}
			fmt.Fprintf(blocks[fill], "M%d %gh%gV20.4H%dz", x*cw, top, w+float64(n-1)*cw, x*cw)
			x += n - 1
			continue
		}
		if d := shape(r); d != "" {
			// Merge what continues.
			n := 1
			for r == '─' && x+n < p.w && cells[x+n] == g {
				n++
			}
			if n > 1 {
				d = strings.Replace(d, "h10", "h"+strconv.Itoa(n*cw), 1)
				d = strings.Replace(d, "h-10", "h-"+strconv.Itoa(n*cw), 1)
			}
			fmt.Fprintf(&shapes, `<path transform="translate(%d)" d="%s"%s/>`, x*cw, d, fill)
			x += n - 1
			continue
		}
		if r > 0x24f && r != '…' && r != '•' || wide == 2 {
			size := ""
			if wide == 2 {
				size = ` font-size="16"`
			}
			fmt.Fprintf(&over, `<text x="%d" y="15"%s%s>%s</text>`, x*cw+wide*cw/2, size, fill, html.EscapeString(g.text))
			continue
		}
		if g.attr[1] {
			fill += ` font-weight="700"`
		}
		if g.attr[3] {
			fill += ` font-style="italic"`
		}
		if runs[fill] == nil {
			runs[fill] = &run{}
			order = append(order, fill)
		}
		fmt.Fprintf(&runs[fill].xs, "%d ", x*cw+cw/2)
		runs[fill].text.WriteString(g.text)
	}
	out := back.String()
	for _, fill := range fills {
		out += `<path d="` + blocks[fill].String() + `"` + fill + "/>"
	}
	out += shapes.String()
	for _, fill := range order {
		r := runs[fill]
		out += `<text x="` + strings.TrimSpace(r.xs.String()) + `" y="15"` + fill + ">" + html.EscapeString(r.text.String()) + "</text>"
	}
	out += over.String()
	if y == p.cy {
		out += fmt.Sprintf(`<rect class="cursor" x="%d" y="1" width="2" height="18"/>`, p.cx*cw)
	}
	return out
}

// shape returns the path of characters that must fill their cell exactly, or "".
func shape(r rune) string {
	const t = "h10v2h-10z" // a horizontal line
	switch {
	case r >= 0x2800 && r < 0x2900:
		d := ""
		for i, at := range [8][2]int{{2, 3}, {2, 7}, {2, 11}, {7, 3}, {7, 7}, {7, 11}, {2, 15}, {7, 15}} {
			if (r-0x2800)>>i&1 != 0 {
				d += fmt.Sprintf("M%d %dh2v2h-2z", at[0]-1, at[1])
			}
		}
		return d
	}
	return map[rune]string{
		'─': "M0 9" + t, '│': "M4 0h2v20h-2z", '┃': "M3 0h4v20h-4z",
		'╭': "M10 9v2q-4 0 -4 4v5h-2v-6q0 -5 6 -5z", '╮': "M0 9v2q4 0 4 4v5h2v-6q0 -5 -6 -5z",
		'╰': "M10 11v-2q-4 0 -4 -4v-5h-2v6q0 5 6 5z", '╯': "M0 11v-2q4 0 4 -4v-5h2v6q0 5 -6 5z",
		'├': "M4 0h2v9h4v2h-4v9h-2z", '┤': "M4 0h2v20h-2v-9h-4v-2h4z",
		'▸': "M3 6l5 4l-5 4z", '▾': "M1 7h8l-4 6z",
		'▓': "M0 0h10v20h-10zM2 2v2h2v-2zM6 7v2h2v-2zM2 12v2h2v-2zM6 16v2h2v-2z",
		'▒': "M0 0h5v5h-5zM5 5h5v5h-5zM0 10h5v5h-5zM5 15h5v5h-5z", '░': "M1 1h2v2h-2zM6 6h2v2h-2zM1 11h2v2h-2zM6 16h2v2h-2z",
		'●': "M1 10a4 4 0 0 1 8 0a4 4 0 0 1 -8 0z", '∙': "M4 9h2v2h-2z",
		'▰': "M3 7h7l-3 7h-7z", '▱': "M3 7h7l-3 7h-7zM4 8l-2.200 5h4.200l2.200 -5z",
	}[r]
}
