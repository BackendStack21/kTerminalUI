package bench

import (
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"

	ktui "github.com/BackendStack21/kTerminalUI"
)

const (
	width, height = 120, 40
	columns       = 12
)

// A frame is a grid of coloured fields. All libraries draw the same ones, and all
// redraw the whole frame, as programs do. The text and styles are prepared in
// advance, because formatting them is not what is being compared.
type field struct {
	text string
	rgb  uint32
	bold bool
}

type scene [][height][columns]field

// sparse is a dashboard in which a single number changes from frame to frame.
func sparse() scene {
	s := make(scene, 10)
	for f := range s {
		for y := range s[f] {
			for x := range s[f][y] {
				s[f][y][x] = field{fmt.Sprintf("%-10s", fmt.Sprintf("r%dc%d", y, x)), uint32(0x406080 + x*0x101010), x%4 == 0}
			}
		}
		s[f][20][5].text = fmt.Sprintf("%-10d", f)
	}
	return s
}

// scroll is a log in which every row moves up by one per frame.
func scroll() scene {
	s := make(scene, 50)
	for f := range s {
		for y := range s[f] {
			for x := range s[f][y] {
				s[f][y][x] = field{fmt.Sprintf("%-10s", "w"+strconv.Itoa((f+y)*7919*(x+1)%100000)), uint32(0x406080 + (f+y+x)%8*0x101010), (f+y+x)%4 == 0}
			}
		}
	}
	return s
}

// status is like scroll, but with two rows above that change without moving.
func status() scene {
	s := scroll()
	for f := range s {
		for y := range s[f][:2] {
			s[f][y] = [columns]field{0: {fmt.Sprintf("%-10s", "load"), 0x808080, false}, 1: {fmt.Sprintf("%-10d", 100+7*f+y), 0x808080, false}}
		}
	}
	return s
}

// change replaces every field in every frame.
func change() scene {
	s := make(scene, 10)
	for f := range s {
		for y := range s[f] {
			for x := range s[f][y] {
				s[f][y][x] = field{fmt.Sprintf("%-10s", "w"+strconv.Itoa((f*height+y)*7919*(x+1)%100000)), uint32(0x406080 + (f+x)%8*0x101010), (f+x)%4 == 0}
			}
		}
	}
	return s
}

// accents is like change, but without a run of ASCII characters anywhere.
func accents() scene {
	s := change()
	for f := range s {
		for y := range s[f] {
			for x := range s[f][y] {
				s[f][y][x].text = strings.NewReplacer("w", "é", "1", "ü", "3", "ñ", "5", "ж", "7", "λ", " ", "·").Replace(s[f][y][x].text)
			}
		}
	}
	return s
}

type countWriter struct{ n int }

func (w *countWriter) Write(b []byte) (int, error) { w.n += len(b); return len(b), nil }

func run(b *testing.B, draw func(b *testing.B, s scene)) {
	b.Run("sparse", func(b *testing.B) { draw(b, sparse()) })
	b.Run("scroll", func(b *testing.B) { draw(b, scroll()) })
	b.Run("status", func(b *testing.B) { draw(b, status()) })
	b.Run("change", func(b *testing.B) { draw(b, change()) })
	b.Run("accents", func(b *testing.B) { draw(b, accents()) })
}

func BenchmarkKTerminalUI(b *testing.B) {
	run(b, func(b *testing.B, s scene) {
		scr, out := ktui.NewScreen(width, height), &countWriter{}
		var buf []byte
		frame := func(i int) {
			scr.Clear()
			v := scr.View()
			for y := range height {
				x := 0
				for _, f := range &s[i%len(s)][y] {
					st := ktui.Style{Fg: ktui.RGB(f.rgb)}
					if f.bold {
						st.Attr = ktui.Bold
					}
					x = v.Print(x, y, st, f.text)
				}
			}
			buf = scr.Render(buf[:0])
			out.Write(buf)
		}
		measure(b, frame, out)
	})
}

type tty struct {
	countWriter
	stop   sync.Once
	closed chan struct{}
}

func (t *tty) Start() error { return nil }
func (t *tty) Stop() error  { t.stop.Do(func() { close(t.closed) }); return nil }
func (t *tty) Drain() error { return nil }
func (t *tty) Close() error { return nil }

func (t *tty) NotifyResize(chan<- bool) {}

func (t *tty) Read([]byte) (int, error) {
	<-t.closed
	return 0, io.EOF
}

func (t *tty) WindowSize() (tcell.WindowSize, error) {
	return tcell.WindowSize{Width: width, Height: height}, nil
}

func BenchmarkTcell(b *testing.B) {
	b.Setenv("TERM", "xterm-256color")
	b.Setenv("COLORTERM", "truecolor")
	run(b, func(b *testing.B, s scene) {
		t := &tty{closed: make(chan struct{})}
		scr, err := tcell.NewTerminfoScreenFromTty(t, tcell.OptNegotiation(false))
		if err == nil {
			err = scr.Init()
		}
		if err != nil {
			b.Fatal(err)
		}
		defer scr.Fini()
		frame := func(i int) {
			scr.Clear()
			for y := range height {
				x := 0
				for _, f := range &s[i%len(s)][y] {
					scr.PutStrStyled(x, y, f.text, tcell.StyleDefault.Foreground(color.NewHexColor(int32(f.rgb))).Bold(f.bold))
					x += 10
				}
			}
			scr.Show()
		}
		measure(b, frame, &t.countWriter)
	})
}

func BenchmarkBubbleTea(b *testing.B) {
	run(b, func(b *testing.B, s scene) {
		out := &countWriter{}
		r := newCursedRenderer(out, []string{"TERM=xterm-256color", "COLORTERM=truecolor"}, width, height)
		teaColorProfile(r, colorprofile.TrueColor)
		teaStart(r)
		// Writing the escape sequences by hand is the fastest way there is to
		// make a view. Programs that use Lip Gloss have to add its cost.
		frame := func(i int) {
			var view strings.Builder
			for y := range height {
				if y > 0 {
					view.WriteByte('\n')
				}
				for _, f := range &s[i%len(s)][y] {
					if f.bold {
						view.WriteString("\x1b[1;38;2;")
					} else {
						view.WriteString("\x1b[38;2;")
					}
					view.WriteString(strconv.Itoa(int(f.rgb >> 16)))
					view.WriteByte(';')
					view.WriteString(strconv.Itoa(int(f.rgb >> 8 & 0xff)))
					view.WriteByte(';')
					view.WriteString(strconv.Itoa(int(f.rgb & 0xff)))
					view.WriteByte('m')
					view.WriteString(f.text)
					view.WriteString("\x1b[m")
				}
			}
			v := tea.NewView(view.String())
			v.AltScreen = true
			teaRender(r, v)
			if _, err := teaFlush(r, false); err != nil {
				b.Fatal(err)
			}
		}
		measure(b, frame, out)
	})
}

func measure(b *testing.B, frame func(i int), out *countWriter) {
	for i := range 50 {
		frame(i)
	}
	out.n = 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		frame(i)
	}
	b.StopTimer()
	// Goroutines left behind by an earlier benchmark would distort this one.
	if n := runtime.NumGoroutine(); n > 8 {
		b.Fatalf("%d goroutines are running", n)
	}
	if out.n == 0 {
		b.Fatal("nothing was written")
	}
	b.ReportMetric(float64(out.n)/float64(b.N), "output-B/op")
}
