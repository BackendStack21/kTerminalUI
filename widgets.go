package ktui

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// The widgets keep only what belongs to the user interface, such as a cursor
// position. The data to show is passed to Draw each time, so there is nothing
// to keep in sync. Handle methods report whether they used the event.

// Gauge fills v from the left up to the given fraction between 0 and 1, with a
// resolution of an eighth of a column.
func (v View) Gauge(st Style, fraction float64) {
	if !(fraction > 0) { // also catches NaN
		fraction = 0
	}
	n := int(min(fraction, 1)*float64(v.W*8) + 0.5)
	for y := 0; y < v.H; y++ {
		for x := 0; x < v.W; x++ {
			v.Set(x, y, st, eighths(n-8*x))
		}
	}
}

// eighths returns a block that covers n eighths of a column from the left.
func eighths(n int) rune {
	if n <= 0 {
		return ' '
	}
	return '█' + rune(8-min(n, 8))
}

// Spark draws the most recent values of data as a bar chart that is one column
// per value. The full height stands for top, or for the highest of these values
// if top is 0.
func (v View) Spark(st Style, data []float64, top float64) {
	if len(data) > v.W {
		data = data[len(data)-v.W:]
	}
	if top <= 0 {
		for _, d := range data {
			if d > top { // unlike max this ignores NaN
				top = d
			}
		}
	}
	for x, d := range data {
		n := 0
		if d > 0 && top > 0 {
			n = int(min(d/top, 1)*float64(v.H*8) + 0.5)
		}
		for y := v.H - 1; y >= 0 && n > 0; y, n = y-1, n-8 {
			v.Set(x, y, st, '▁'+rune(min(n, 8)-1))
		}
	}
}

// Progress is a progress bar with a colour gradient and a percentage. If Smooth
// is set it glides to new values, which takes Options.Tick to be seen.
type Progress struct {
	From, To  Color // gradient, or a solid From if To is not set
	Track     Style // of the part to be done
	NoPercent bool
	Smooth    bool

	shown float64
	drawn time.Time
}

// Draw shows a fraction between 0 and 1.
func (p *Progress) Draw(v View, fraction float64) {
	if !(fraction > 0) {
		fraction = 0
	}
	fraction = min(fraction, 1)
	if now := time.Now(); p.Smooth && !p.drawn.IsZero() {
		p.step(fraction, now.Sub(p.drawn))
		p.drawn = now
	} else {
		p.shown, p.drawn = fraction, now
	}
	if !p.NoPercent {
		var b [4]byte
		percent := int(p.shown*100 + 0.5)
		if p.shown < 1 {
			percent = min(percent, 99)
		}
		t := append(appendInt(b[:0], percent), '%')
		label := v.CutRight(5)
		for i, c := range t {
			label.Set(label.W-len(t)+i, 0, Style{}, rune(c))
		}
	}
	v = v.Paint(p.Track)
	n := int(p.shown*float64(v.W*8) + 0.5)
	for x := 0; x < v.W && n > 8*x; x++ {
		c := p.From
		if p.To != 0 && v.W > 1 {
			c = Blend(p.From, p.To, float64(x)/float64(v.W-1))
		}
		for y := 0; y < v.H; y++ {
			v.Set(x, y, Style{Fg: c}, eighths(n-8*x))
		}
	}
}

// step covers most of the distance to the target in about a third of a second.
func (p *Progress) step(target float64, elapsed time.Duration) {
	p.shown += (target - p.shown) * (1 - math.Exp(-elapsed.Seconds()*8))
	if math.Abs(target-p.shown) < 0.002 {
		p.shown = target
	}
}

// Blend mixes two colours, from a at t = 0 to b at t = 1. For indexed colours it goes
// by what they usually look like.
func Blend(a, b Color, t float64) Color {
	a, b = toRGB(a), toRGB(b)
	if !(t > 0) {
		t = 0
	}
	t = min(t, 1)
	mixed := Color(0)
	for shift := 0; shift <= 16; shift += 8 {
		x, y := float64(a>>shift&0xff), float64(b>>shift&0xff)
		mixed |= Color(x+(y-x)*t+0.5) << shift
	}
	return colorRGB | mixed
}

// Spinner is an animation that shows that something is going on. It needs
// Options.Tick, but nothing else to keep it going:
//
//	v.Print(0, 0, st, ktui.SpinDot.Frame(time.Now()))
type Spinner struct {
	Frames []string
	Every  time.Duration
}

var (
	SpinLine      = Spinner{[]string{"|", "/", "-", "\\"}, time.Second / 10}
	SpinDot       = Spinner{[]string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}, time.Second / 10}
	SpinMiniDot   = Spinner{[]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}, time.Second / 12}
	SpinJump      = Spinner{[]string{"⢄", "⢂", "⢁", "⡁", "⡈", "⡐", "⡠"}, time.Second / 10}
	SpinPulse     = Spinner{[]string{"█", "▓", "▒", "░"}, time.Second / 8}
	SpinPoints    = Spinner{[]string{"∙∙∙", "●∙∙", "∙●∙", "∙∙●"}, time.Second / 7}
	SpinGlobe     = Spinner{[]string{"🌍", "🌎", "🌏"}, time.Second / 4}
	SpinMoon      = Spinner{[]string{"🌑", "🌒", "🌓", "🌔", "🌕", "🌖", "🌗", "🌘"}, time.Second / 8}
	SpinMonkey    = Spinner{[]string{"🙈", "🙉", "🙊"}, time.Second / 3}
	SpinMeter     = Spinner{[]string{"▱▱▱", "▰▱▱", "▰▰▱", "▰▰▰", "▰▰▱", "▰▱▱"}, time.Second / 7}
	SpinHamburger = Spinner{[]string{"☱", "☲", "☴", "☲"}, time.Second / 3}
	SpinEllipsis  = Spinner{[]string{"", ".", "..", "..."}, time.Second / 3}
)

// Frame returns what to show at the given time.
func (s Spinner) Frame(now time.Time) string {
	if len(s.Frames) == 0 {
		return ""
	}
	return s.Frames[uint64(now.UnixNano())/uint64(max(s.Every, 1))%uint64(len(s.Frames))]
}

// Stopwatch measures time while it is running. The zero value is stopped at 0.
type Stopwatch struct {
	before time.Duration
	since  time.Time // zero if stopped
}

// Start starts or continues measuring.
func (s *Stopwatch) Start() {
	if s.since.IsZero() {
		s.since = time.Now()
	}
}

// Stop stops measuring. The time so far is kept.
func (s *Stopwatch) Stop() { s.before, s.since = s.Elapsed(), time.Time{} }

// Toggle stops or starts it.
func (s *Stopwatch) Toggle() {
	if s.Running() {
		s.Stop()
	} else {
		s.Start()
	}
}

// Reset sets the time to 0. A running stopwatch keeps running.
func (s *Stopwatch) Reset() {
	s.before = 0
	if s.Running() {
		s.since = time.Now()
	}
}

// Running reports whether time is being measured.
func (s *Stopwatch) Running() bool { return !s.since.IsZero() }

// Elapsed returns the time measured. Use its Truncate method before showing it.
func (s *Stopwatch) Elapsed() time.Duration {
	if s.since.IsZero() {
		return s.before
	}
	return s.before + time.Since(s.since)
}

// Timer is a [Stopwatch] that counts down. It keeps running when the time is over,
// so check Done, for example on every EventTick.
type Timer struct {
	Stopwatch
	Timeout time.Duration
}

// Left returns the time left, which is never negative.
func (t *Timer) Left() time.Duration { return max(t.Timeout-t.Elapsed(), 0) }

// Done reports whether the time is over.
func (t *Timer) Done() bool { return t.Left() == 0 }

// Pager divides items into pages. Call Bounds first, to tell it how many there are.
type Pager struct {
	Page    int // counting from 0
	PerPage int // 0 means 10
	total   int
}

// Bounds returns the range of items that are on the current page out of n.
func (p *Pager) Bounds(n int) (from, to int) {
	p.total = max(n, 0)
	p.Page = min(max(p.Page, 0), p.Pages()-1)
	per := p.per()
	from = p.Page * per
	return from, from + min(per, p.total-from)
}

func (p *Pager) per() int {
	if p.PerPage <= 0 {
		return 10
	}
	return p.PerPage
}

// Pages returns the number of pages, which is at least 1.
func (p *Pager) Pages() int { return max((p.total-1)/p.per()+1, 1) }

// Draw shows a dot per page, or numbers if there is no room for that.
func (p *Pager) Draw(v View) {
	pages := p.Pages()
	if pages > v.W {
		x := v.Print(0, 0, Style{}, strconv.Itoa(p.Page+1))
		v.Print(v.Print(x, 0, Style{Attr: Dim}, "/"), 0, Style{Attr: Dim}, strconv.Itoa(pages))
		return
	}
	for i := 0; i < pages; i++ {
		if i == p.Page {
			v.Set(i, 0, Style{}, '●')
		} else {
			v.Set(i, 0, Style{Attr: Dim}, '○')
		}
	}
}

// Handle processes Left, Right, the paging keys, Home and End.
func (p *Pager) Handle(ev Event) bool {
	page := p.Page
	switch ev.Key {
	case KeyLeft, KeyPgUp:
		page--
	case KeyRight, KeyPgDn:
		page++
	case KeyHome:
		page = 0
	case KeyEnd:
		page = p.Pages() - 1
	default:
		return false
	}
	p.Page = min(max(page, 0), p.Pages()-1)
	return true
}

// Binding is an action and the keys that trigger it, for use with [Help].
type Binding struct {
	Help     string // what it does
	Keys     []Key
	Label    string // how to show the keys, "" means by their names
	Disabled bool   // neither triggers nor is shown
}

// Bind returns a binding.
func Bind(help string, keys ...Key) Binding { return Binding{Help: help, Keys: keys} }

// Is reports whether ev triggers the binding.
func (b Binding) Is(ev Event) bool {
	if b.Disabled || ev.Key == 0 {
		return false
	}
	for _, k := range b.Keys {
		if k == ev.Key {
			return true
		}
	}
	return false
}

func (b Binding) label() string {
	if b.Label != "" {
		return b.Label
	}
	names := make([]string, len(b.Keys))
	for i, k := range b.Keys {
		switch k {
		case KeyUp:
			names[i] = "↑"
		case KeyDown:
			names[i] = "↓"
		case KeyLeft:
			names[i] = "←"
		case KeyRight:
			names[i] = "→"
		default:
			names[i] = k.String()
		}
	}
	return strings.Join(names, "/")
}

// Help shows key bindings.
type Help struct {
	Full bool  // show a column per group instead of a single line
	Key  Style // zero means Bold
	Text Style // zero means Dim
}

// Draw shows the bindings that are enabled. What does not fit is left out, except
// that the first column is clipped.
func (h Help) Draw(v View, groups ...[]Binding) {
	if h.Key == (Style{}) {
		h.Key.Attr = Bold
	}
	if h.Text == (Style{}) {
		h.Text.Attr = Dim
	}
	x := 0
	for _, g := range groups {
		if h.Full {
			keys, text, y := 0, 0, 0
			for _, b := range g {
				if !b.Disabled {
					keys, text = max(keys, Width(b.label())), max(text, Width(b.Help))
				}
			}
			if keys+text == 0 {
				continue
			}
			if x > 0 && x+keys+1+text > v.W {
				return
			}
			for _, b := range g {
				if !b.Disabled {
					v.Print(x, y, h.Key, b.label())
					v.Print(x+keys+1, y, h.Text, b.Help)
					y++
				}
			}
			x += keys + text + 4
			continue
		}
		for _, b := range g {
			if b.Disabled {
				continue
			}
			label, gap := b.label(), 0
			if x > 0 {
				gap = 3
			}
			if x+gap+Width(label)+1+Width(b.Help) > v.W {
				v.Print(x, 0, h.Text, " …")
				return
			}
			if gap > 0 {
				v.Print(x, 0, h.Text, " • ")
			}
			x = v.Print(x+gap, 0, h.Key, label) + 1
			x = v.Print(x, 0, h.Text, b.Help)
		}
	}
}

// Vi translates the movement keys of vi to those that the widgets understand, for
// example list.Handle(ktui.Vi(ev)). The same technique serves for any other key
// bindings. Do not use it while the user is typing text, such as when Picker.Typing
// is set.
func Vi(ev Event) Event {
	switch ev.Key {
	case 'h':
		ev.Key = KeyLeft
	case 'j':
		ev.Key = KeyDown
	case 'k':
		ev.Key = KeyUp
	case 'l':
		ev.Key = KeyRight
	case 'g':
		ev.Key = KeyHome
	case 'G':
		ev.Key = KeyEnd
	case Ctrl | 'b':
		ev.Key = KeyPgUp
	case Ctrl | 'f':
		ev.Key = KeyPgDn
	}
	return ev
}
