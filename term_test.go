//go:build linux || darwin

package ktui

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// pty is the other side of a terminal.
type pty struct {
	t      *testing.T
	master int
	slave  int // for the Term under test, which closes it
	spare  int // keeps the terminal alive when that happens

	stop, stopped chan struct{}

	mu  sync.Mutex
	out bytes.Buffer
}

func newPTY(t *testing.T) *pty {
	t.Helper()
	master, err := syscall.Open("/dev/ptmx", syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		t.Skip("no pseudo-terminals:", err)
	}
	path, err := unlockPTY(master)
	if err != nil {
		t.Fatal(err)
	}
	p := &pty{t: t, master: master, stop: make(chan struct{}), stopped: make(chan struct{})}
	for _, fd := range []*int{&p.slave, &p.spare} {
		*fd, err = syscall.Open(path, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	p.resize(80, 24)
	go p.read()
	t.Cleanup(func() {
		p.hangUp()
		syscall.Close(p.spare)
	})
	return p
}

// read collects output. It must not block in read(2), because closing the master
// only hangs up the terminal once nobody uses it any more.
func (p *pty) read() {
	defer close(p.stopped)
	buf := make([]byte, 4096)
	for {
		select {
		case <-p.stop:
			return
		default:
		}
		var set syscall.FdSet
		const word = int(unsafe.Sizeof(set.Bits[0])) * 8
		set.Bits[p.master/word] |= 1 << (p.master % word)
		tv := syscall.NsecToTimeval(int64(10 * time.Millisecond))
		if sysSelect(p.master+1, &set, &tv) != nil || set.Bits[p.master/word] == 0 {
			continue
		}
		if n, _ := syscall.Read(p.master, buf); n > 0 {
			p.mu.Lock()
			p.out.Write(buf[:n])
			p.mu.Unlock()
		}
	}
}

// hangUp closes the terminal like closing its window does.
func (p *pty) hangUp() {
	select {
	case <-p.stop:
		return
	default:
	}
	close(p.stop)
	<-p.stopped
	syscall.Close(p.master)
}

func (p *pty) open(opt Options) *Term {
	p.t.Helper()
	term, err := open(p.slave, opt)
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { term.Close() })
	return term
}

func (p *pty) resize(w, h uint16) {
	ws := [4]uint16{h, w}
	if err := ioctl(p.master, syscall.TIOCSWINSZ, unsafe.Pointer(&ws)); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pty) typed(s string) {
	if err := p.write(s); err != nil {
		p.t.Fatal(err)
	}
}

// write writes all of s, which some systems do not do at once.
func (p *pty) write(s string) error {
	for s != "" {
		n, err := syscall.Write(p.master, []byte(s))
		if n > 0 {
			s = s[n:]
		}
		if err == syscall.EAGAIN {
			time.Sleep(time.Millisecond)
		} else if err != nil && err != syscall.EINTR {
			return err
		}
	}
	return nil
}

// expect waits until the program has written s, or what it wrote turns into s.
func (p *pty) expect(s string, view ...func(out []byte) string) {
	p.t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		p.mu.Lock()
		found := bytes.Contains(p.out.Bytes(), []byte(s))
		if view != nil {
			found = view[0](p.out.Bytes()) == s
		}
		p.mu.Unlock()
		if found {
			return
		}
	}
	p.t.Fatalf("no %q in output %q", s, p.out.String())
}

func (p *pty) termios() syscall.Termios {
	var tio syscall.Termios
	get, _ := termiosRequests()
	if err := ioctl(p.spare, get, unsafe.Pointer(&tio)); err != nil {
		p.t.Fatal(err)
	}
	return tio
}

func poll(t *testing.T, term *Term) Event {
	t.Helper()
	ev, ok := term.Poll(5 * time.Second)
	if !ok {
		t.Fatal("no event")
	}
	return ev
}

func TestTermLifecycle(t *testing.T) {
	p := newPTY(t)
	before := p.termios()
	term := p.open(Options{Mouse: true})
	if term.W != 80 || term.H != 24 {
		t.Errorf("size is %dx%d", term.W, term.H)
	}
	p.expect(enterSeq + mouseOn)
	if raw := p.termios(); raw.Lflag&(syscall.ICANON|syscall.ECHO|syscall.ISIG) != 0 || raw.Oflag&syscall.OPOST != 0 {
		t.Errorf("terminal is not raw: %+v", raw)
	}

	term.View().Print(0, 0, Style{}, "hello")
	if err := term.Flush(); err != nil {
		t.Fatal(err)
	}
	p.expect("hello")

	ran := false
	if err := term.Pause(func() {
		ran = true
		if p.termios() != before {
			t.Error("terminal is not restored while paused")
		}
	}); err != nil || !ran {
		t.Error("Pause:", err)
	}
	p.expect(mouseOff + leaveSeq + enterSeq + mouseOn)

	// The cursor's shape is restored even if there was a resize and no cursor
	// since it was set.
	term.Cursor = CursorBar
	term.Clear()
	term.View().Cursor(0, 0)
	term.Flush()
	p.expect("\x1b[6 q")
	term.fit()
	term.Clear()
	term.Flush()

	if err := term.Close(); err != nil {
		t.Error(err)
	}
	term.Close()
	term.Post("ignored")
	p.expect("\x1b[0 q" + mouseOff + leaveSeq)
	if after := p.termios(); after != before {
		t.Errorf("terminal is not restored:\n%+v\n%+v", before, after)
	}
}

func TestTermEvents(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{})

	p.typed("a\x1b[A\x1b[200~x\ry\x1b[201~")
	for _, want := range []Event{key('a'), key(KeyUp), {Kind: EventPaste, Text: "x\ny"}} {
		if ev := poll(t, term); ev != want {
			t.Errorf("got %+v, want %+v", ev, want)
		}
	}

	start := time.Now()
	p.typed("\x1b")
	if ev := poll(t, term); ev.Key != KeyEsc {
		t.Errorf("got %+v, want Esc", ev)
	}
	if d := time.Since(start); d < escDelay {
		t.Error("Esc was reported after only", d)
	}

	if ev, ok := term.Poll(0); ok {
		t.Errorf("unexpected %+v", ev)
	}
	start = time.Now()
	if ev, ok := term.Poll(20 * time.Millisecond); ok || time.Since(start) < 20*time.Millisecond {
		t.Errorf("Poll returned %+v after %v", ev, time.Since(start))
	}

	p.resize(100, 30)
	syscall.Kill(os.Getpid(), syscall.SIGWINCH)
	if ev := poll(t, term); ev.Kind != EventResize || ev.X != 100 || ev.Y != 30 || term.W != 100 {
		t.Errorf("got %+v, want resize", ev)
	}
	syscall.Kill(os.Getpid(), syscall.SIGCONT)
	if ev := poll(t, term); ev.Kind != EventResize {
		t.Errorf("got %+v, want resize", ev)
	}
	p.expect(restoreSeq + enterSeq)

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
	for i := 0; i < 2; i++ {
		if ev := poll(t, term); ev.Kind != EventQuit {
			t.Errorf("got %+v, want quit", ev)
		}
	}
}

func TestTermTick(t *testing.T) {
	p := newPTY(t)
	start := time.Now()
	term := p.open(Options{Tick: 10 * time.Millisecond})
	for i := 0; i < 5; i++ {
		if ev := poll(t, term); ev.Kind != EventTick {
			t.Errorf("got %+v, want tick", ev)
		}
	}
	if d := time.Since(start); d < 45*time.Millisecond {
		t.Error("five ticks after", d)
	}
}

func TestTermPost(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{})
	const senders, each = 8, 2000
	for i := 0; i < senders; i++ {
		go func() {
			for n := 0; n < each; n++ {
				term.Post(n)
			}
		}()
	}
	for i := 0; i < senders*each; i++ {
		if ev := poll(t, term); ev.Kind != EventUser {
			t.Fatalf("got %+v", ev)
		}
	}

	// Keys must get through a flood of posts.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				term.Post(0)
				time.Sleep(time.Microsecond)
			}
		}
	}()
	p.typed("q")
	for end := time.Now().Add(5 * time.Second); ; {
		if poll(t, term).Key == 'q' {
			break
		}
		if time.Now().After(end) {
			t.Fatal("key press was starved")
		}
	}
}

func TestRun(t *testing.T) {
	p := newPTY(t)
	before := p.termios()
	term := p.open(Options{})
	text := "READY" // shares no cell with what follows, so all of that is sent
	go func() {
		p.expect("READY")
		p.typed("a")
		p.expect("k-a")
		p.typed("q")
	}()
	err := term.Run(func(v View) { v.Print(0, 0, Style{}, text) }, func(ev Event) bool {
		text = "k-" + ev.Key.String()
		return ev.Key != 'q'
	})
	if err != nil || p.termios() != before {
		t.Error("Run:", err)
	}
}

func TestRunPanic(t *testing.T) {
	p := newPTY(t)
	before := p.termios()
	term := p.open(Options{})
	defer func() {
		if recover() == nil || p.termios() != before {
			t.Error("terminal is not restored after a panic")
		}
		p.expect(leaveSeq)
	}()
	term.Run(func(View) { panic("oops") }, nil)
}

func TestHangup(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{})
	time.AfterFunc(50*time.Millisecond, p.hangUp)
	done := make(chan error, 1)
	go func() {
		done <- term.Run(func(View) {}, func(Event) bool { return true })
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrTerminated) {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still running after the terminal is gone")
	}
}

// TestOpen goes through /dev/tty, which needs a session of its own.
func TestOpen(t *testing.T) {
	if os.Getenv("KTUI_CHILD") != "" {
		term, err := Open(Options{})
		if err != nil {
			os.Stderr.WriteString(err.Error())
			os.Exit(1)
		}
		err = term.Run(func(v View) { v.Print(0, 0, Style{}, "child is up") },
			func(ev Event) bool {
				switch ev.Key {
				case 's':
					select {} // stuck
				case 'z':
					term.Suspend()
				case 'S':
					syscall.Kill(0, syscall.SIGSTOP)
				}
				return ev.Key != 'q'
			})
		fmt.Fprintln(os.Stderr, "ended with", err)
		os.Exit(42)
	}
	p, cmd, stderr := startChild(t)
	p.typed("q")
	cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 42 {
		t.Errorf("exit code %d, stderr %q", code, stderr.String())
	}
	p.expect(leaveSeq)
}

func startChild(t *testing.T) (*pty, *exec.Cmd, *strings.Builder) {
	t.Helper()
	p := newPTY(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestOpen$")
	cmd.Env = append(os.Environ(), "KTUI_CHILD=1")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	tty := os.NewFile(uintptr(p.slave), "tty")
	defer tty.Close()
	cmd.ExtraFiles = []*os.File{tty}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p.expect("child is up")
	return p, cmd, &stderr
}

// TestChaos runs a program while the terminal sends garbage, changes size and
// signals and posts pour in. It must survive that and still react to a key.
func TestChaos(t *testing.T) {
	p := newPTY(t)
	before := p.termios()
	term := p.open(Options{Mouse: true, Tick: time.Millisecond})
	stop := make(chan struct{})
	var wg sync.WaitGroup
	storm := func(f func(r *rand.Rand)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := rand.New(rand.NewSource(1)); ; {
				select {
				case <-stop:
					return
				default:
					f(r)
				}
			}
		}()
	}
	storm(func(r *rand.Rand) {
		time.Sleep(100 * time.Microsecond)
		syscall.Kill(os.Getpid(), []syscall.Signal{syscall.SIGWINCH, syscall.SIGURG, syscall.SIGWINCH, syscall.SIGCONT}[r.Intn(4)])
	})
	storm(func(r *rand.Rand) {
		time.Sleep(time.Millisecond)
		p.resize(uint16(1+r.Intn(200)), uint16(1+r.Intn(60)))
	})
	storm(func(r *rand.Rand) {
		time.Sleep(10 * time.Microsecond)
		term.Post(r)
	})
	finished, joined := make(chan struct{}), make(chan struct{})
	defer func() { close(finished); <-joined }()
	go func() {
		defer close(joined)
		r := rand.New(rand.NewSource(2))
		for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(100 * time.Microsecond) {
			in := inputs[r.Intn(len(inputs))].in
			in = in[r.Intn(len(in)):]
			if strings.Contains(in, "\x1b[200~") {
				continue // unfinished pastes swallow everything
			}
			p.typed(strings.ReplaceAll(in, "Q", ""))
		}
		close(stop)
		wg.Wait()
		for { // SIGCONT makes us drop pending input
			p.typed("\x1b[201~  Q")
			select {
			case <-finished:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	var l List
	err := term.Run(func(v View) {
		l.Draw(v.CutLeft(20), 1000, func(v View, i int) { v.Print(0, 0, Style{}, samples[i%len(samples)]) })
		v.Box(Double, Style{}, "chaos").Text(Style{}, strings.Join(samples, " "), 0)
	}, func(ev Event) bool {
		l.Handle(ev)
		return ev.Key != 'Q'
	})
	if err != nil {
		t.Error(err)
	}
	if p.termios() != before {
		t.Error("terminal is not restored")
	}
	select {
	case <-stop:
	default:
		t.Error("ended early")
	}
}

func TestDetectColors(t *testing.T) {
	for _, tc := range []struct {
		env  string
		want Colors
	}{
		{"", NoColor},
		{"TERM=dumb", NoColor},
		{"TERM=linux", Colors16},
		{"TERM=xterm-256color", Colors256},
		{"TERM=xterm-kitty", TrueColor},
		{"TERM=xterm COLORTERM=truecolor", TrueColor},
		{"TERM=xterm COLORTERM=truecolor NO_COLOR=1", NoColor},
	} {
		got := detectColors(func(name string) (string, bool) {
			for _, kv := range strings.Fields(tc.env) {
				if k, v, _ := strings.Cut(kv, "="); k == name {
					return v, true
				}
			}
			return "", false
		})
		if got != tc.want {
			t.Errorf("%q: got %v, want %v", tc.env, got, tc.want)
		}
	}
}
