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
