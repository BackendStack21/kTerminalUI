//go:build linux || darwin

package ktui

import (
	"bytes"
	"math"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// collect returns what happens until nothing does for a while.
func collect(term *Term) string {
	s := ""
	for {
		ev, ok := term.Poll(100 * time.Millisecond)
		if !ok {
			return strings.TrimSpace(s)
		}
		switch ev.Kind {
		case EventPaste:
			s += "paste "
		case EventResize:
			s += "resize "
		case EventUser:
			s += "post "
		case EventQuit:
			return s + "quit"
		default:
			s += ev.Key.String() + " "
		}
	}
}

// TestSlowProgram takes longer to handle an event than the terminal takes to send
// the rest of an escape sequence.
func TestSlowProgram(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{Mouse: true})
	p.typed("x\x1b")
	if ev := poll(t, term); ev.Key != 'x' {
		t.Error(ev)
	}
	p.typed("[A")
	time.Sleep(2 * escDelay)
	if got := collect(term); got != "up" {
		t.Error("a sequence that was complete long ago became", got)
	}

	go func() {
		for i := 0; i < 40; i++ {
			syscall.Write(p.master, []byte(strings.Repeat("\x1b[<65;10;30M", 40)))
		}
	}()
	for n := 0; n < 40*40; n++ {
		if ev := poll(t, term); ev.Key != WheelDown {
			t.Fatal("got", ev.Key)
		}
		if n%200 == 0 {
			time.Sleep(2 * escDelay)
		}
	}
}

// TestStarvation has a program that does not keep up with the ticks.
func TestStarvation(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{Tick: time.Millisecond})
	p.typed("a")
	p.resize(50, 20)
	syscall.Kill(os.Getpid(), syscall.SIGWINCH)
	term.Post(1)
	term.Post(2)
	seen := map[EventKind]int{}
	for i := 0; i < 20; i++ {
		seen[poll(t, term).Kind]++
		time.Sleep(3 * time.Millisecond)
	}
	if seen[EventKey] != 1 || seen[EventUser] != 2 || seen[EventResize] == 0 || seen[EventTick] < 10 {
		t.Error(seen)
	}
}

func TestPause(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{})
	p.typed("\x1b[200~abc")
	term.Poll(20 * time.Millisecond)
	// The end of the paste is going to be lost.
	if err := term.Pause(func() { p.resize(40, 10) }); err != nil {
		t.Fatal(err)
	}
	p.typed("q")
	if got := collect(term); got != "resize q" && got != "q resize" || term.W != 40 {
		t.Errorf("got %q, width %d", got, term.W)
	}
	for i := 0; i < 300; i++ {
		term.Pause(func() { syscall.Kill(os.Getpid(), syscall.SIGINT) })
		if ev, ok := term.Poll(0); ok {
			t.Fatalf("round %d: got %+v from a Ctrl+C for another program", i, ev)
		}
	}
	time.Sleep(pauseEnd)
	syscall.Kill(os.Getpid(), syscall.SIGINT)
	if got := collect(term); got != "quit" {
		t.Errorf("after SIGINT got %q", got)
	}

	for _, fn := range []func(term *Term){
		func(*Term) { panic("oops") },
		func(term *Term) { term.Close() },
	} {
		p := newPTY(t)
		term := p.open(Options{})
		func() {
			defer func() { recover() }()
			defer term.Close()
			term.Pause(func() { fn(term) })
		}()
		time.Sleep(20 * time.Millisecond)
		p.mu.Lock()
		if n := bytes.Count(p.out.Bytes(), []byte(leaveSeq)); n != 1 {
			t.Errorf("restored %d times", n)
		}
		p.mu.Unlock()
	}
}

// TestExtremes waits for very long, and closes terminals while a frame is drawn.
func TestExtremes(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{Tick: math.MaxInt64})
	time.AfterFunc(20*time.Millisecond, func() { syscall.Write(p.master, []byte("q")) })
	if ev, ok := term.Poll(math.MaxInt64); !ok || ev.Key != 'q' {
		t.Errorf("got %+v", ev)
	}
	for i := 0; i < 10; i++ {
		p := newPTY(t)
		term := p.open(Options{Tick: time.Millisecond})
		time.AfterFunc(20*time.Millisecond, p.hangUp)
		n := 0
		err := term.Run(func(v View) {
			n++
			time.Sleep(3 * time.Millisecond)
			v.Print(0, 0, Style{}, strconv.Itoa(n))
		}, func(Event) bool { return true })
		if err != ErrTerminated {
			t.Error(err)
		}
	}
}

// TestStuck sends SIGTERM to a program that does not react to it.
func TestStuck(t *testing.T) {
	p, cmd, _ := startChild(t)
	p.typed("s")
	time.Sleep(50 * time.Millisecond)
	for i := 0; i < 2; i++ {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1100 * time.Millisecond)
	}
	timer := time.AfterFunc(5*time.Second, func() { cmd.Process.Kill() })
	defer timer.Stop()
	cmd.Wait()
	if got := cmd.ProcessState.Sys().(syscall.WaitStatus); got.Signal() != syscall.SIGTERM {
		t.Error("child:", cmd.ProcessState)
	}
}

// FuzzTermContract uses a terminal in arbitrary ways. Posts and keys must arrive
// once and in order, except that Pause may lose keys. A resize must be reported,
// waiting must take as long as asked, and in the end everything is restored.
func FuzzTermContract(f *testing.F) {
	f.Add([]byte("abcabc"))
	f.Add([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 0, 2, 5, 9, 9, 9})
	f.Add([]byte{1, 1, 1, 5, 1, 1, 4, 9, 2, 0, 6, 9, 9, 0, 7, 0, 9, 9})
	f.Fuzz(func(t *testing.T, script []byte) {
		p := newPTY(t)
		before := p.termios()
		tick := time.Duration(0)
		if len(script)%3 == 0 {
			tick = 2 * time.Millisecond
		}
		term := p.open(Options{Mouse: len(script)%2 == 0, Tick: tick})
		var (
			typed, got    []byte // keys
			posted, taken int
			w, h          = 80, 24 // as last told
			pauses        int
			resizes       bool
		)
		take := func(ev Event) {
			switch ev.Kind {
			case EventKey:
				got = append(got, byte(ev.Key))
			case EventUser:
				if ev.Data != taken {
					t.Fatalf("got post %v, want %d", ev.Data, taken)
				}
				taken++
			case EventResize:
				if w, h = ev.X, ev.Y; w != term.W || h != term.H {
					t.Fatalf("told %dx%d, is %dx%d", w, h, term.W, term.H)
				}
			case EventTick:
				if tick == 0 {
					t.Fatal("unexpected tick")
				}
			default:
				t.Fatalf("got %+v", ev)
			}
		}
		for _, op := range script[:min(len(script), 40)] {
			switch op % 10 {
			case 0, 1:
				c := 'a' + op%26
				typed = append(typed, c)
				p.typed(string(rune(c)))
			case 2, 3:
				term.Post(posted)
				posted++
			case 4:
				p.resize(uint16(20+op), uint16(5+op%20))
				syscall.Kill(os.Getpid(), syscall.SIGWINCH)
				resizes = true
			case 5:
				if err := term.Pause(func() {
					if p.termios() != before {
						t.Error("not restored while paused")
					}
				}); err != nil {
					t.Fatal(err)
				}
				pauses++
				typed, got = nil, nil
			case 6:
				term.Clear()
				term.Cursor = CursorShape(op % 7)
				term.View().Print(0, 0, Style{Fg: Red}, string(rune(op)))
				term.View().Cursor(1, 1)
				if err := term.Flush(); err != nil {
					t.Fatal(err)
				}
			case 7:
				if ev, ok := term.Poll(0); ok {
					take(ev)
				}
			default:
				d := time.Duration(op%4) * time.Millisecond
				start := time.Now()
				if ev, ok := term.Poll(d); ok {
					take(ev)
				} else if spent := time.Since(start); spent < d {
					t.Fatalf("Poll(%v) gave up after %v", d, spent)
				}
			}
		}
		// What is left has to arrive soon.
		for end := time.Now().Add(5 * time.Second); taken < posted || !bytes.HasSuffix(got, typed) || resizes && (w != term.W || !p.sized(w, h)); {
			if ev, ok := term.Poll(time.Second); ok {
				take(ev)
			}
			if time.Now().After(end) {
				t.Fatalf("posts %d of %d, keys %q of %q, size %dx%d", taken, posted, got, typed, w, h)
			}
		}
		if pauses == 0 && !bytes.Equal(got, typed) {
			t.Fatalf("typed %q, got %q", typed, got)
		}
		if err := term.Close(); err != nil {
			t.Fatal(err)
		}
		if p.termios() != before {
			t.Fatal("not restored")
		}
		term.Close() // does nothing
		p.expect(strings.Repeat("|", pauses+1), func(out []byte) string {
			return strings.Repeat("|", bytes.Count(out, []byte(leaveSeq)))
		})
		p.mu.Lock()
		defer p.mu.Unlock()
		out := p.out.Bytes()
		if in, back := bytes.Count(out, []byte(enterSeq)), bytes.Count(out, []byte(leaveSeq)); in != pauses+1 || back != pauses+1 {
			t.Fatalf("entered %d times and left %d times with %d pauses", in, back, pauses)
		}
		if i := bytes.LastIndex(out, []byte(" q")); i > 0 && out[i-1] != '0' {
			t.Fatal("cursor shape is not restored")
		}
	})
}

func (p *pty) sized(w, h int) bool {
	var ws [4]uint16
	if err := ioctl(p.spare, syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil {
		p.t.Fatal(err)
	}
	return int(ws[0]) == h && int(ws[1]) == w
}
