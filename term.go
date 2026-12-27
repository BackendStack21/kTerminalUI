//go:build linux || darwin

package ktui

import (
	"encoding/base64"
	"errors"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// ErrTerminated is returned by [Term.Run] when the terminal was closed or the
// process was asked to terminate by a signal.
var ErrTerminated = errors.New("ktui: terminated")

const (
	// escDelay is how long to wait for the rest of an escape sequence before
	// concluding that the user pressed Esc.
	escDelay = 50 * time.Millisecond

	// frameTime bounds how long Run handles events before drawing.
	frameTime = 16 * time.Millisecond
)

// Alternate screen, no auto-wrap, bracketed paste, grapheme clustering, kitty
// keyboard protocol level 1. Terminals ignore what they do not know.
const (
	enterSeq = "\x1b[?1049h\x1b[?7l\x1b[?2004h\x1b[?2027h\x1b[>1u"
	leaveSeq = "\x1b[<u\x1b[?2027l\x1b[?2004l\x1b[?7h\x1b[0m\x1b[?25h\x1b[?1049l"
	mouseOn  = "\x1b[?1000h\x1b[?1002h\x1b[?1006h"
	mouseOff = "\x1b[?1006l\x1b[?1002l\x1b[?1000l"
)

// Options configures a [Term]. The zero value is fine.
type Options struct {
	// Mouse enables mouse events. Users then need to hold Shift (Option in
	// some macOS terminals) to select text.
	Mouse bool

	// Tick, if positive, delivers an EventTick at this interval.
	Tick time.Duration
}

// Term is the controlling terminal in full-screen mode. Its methods must be
// called from one goroutine, except for Post.
type Term struct {
	Screen

	opt    Options
	fd     int
	saved  syscall.Termios
	out    []byte
	dec    decoder
	stale  time.Time // when partial input becomes final
	ticked time.Time
	batch  []any // posted data being delivered
	refit  bool  // the terminal was resized
	done   bool  // the terminal is gone or we are asked to quit

	wakeR, wakeW int
	signals      chan os.Signal

	mu      sync.Mutex // protects the rest
	posts   []any
	resized bool
	resumed bool
	quit    bool
	paused  bool
	closed  bool
}

// Open takes over the terminal. It uses /dev/tty, so standard input and output
// may be redirected. Call Close to give the terminal back.
func Open(opt Options) (*Term, error) {
	fd, err := syscall.Open("/dev/tty", syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: "/dev/tty", Err: err}
	}
	t, err := open(fd, opt)
	if err != nil {
		syscall.Close(fd)
		return nil, err
	}
	return t, nil
}

func open(fd int, opt Options) (*Term, error) {
	t := &Term{fd: fd, opt: opt, ticked: time.Now()}
	t.Colors = detectColors(syscall.Getenv)
	get, _ := termiosRequests()
	if err := ioctl(fd, get, unsafe.Pointer(&t.saved)); err != nil {
		return nil, os.NewSyscallError("ioctl", err)
	}

	var p [2]int
	syscall.ForkLock.RLock()
	err := syscall.Pipe(p[:])
	if err == nil {
		syscall.CloseOnExec(p[0])
		syscall.CloseOnExec(p[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, os.NewSyscallError("pipe", err)
	}
	syscall.SetNonblock(p[0], true)
	syscall.SetNonblock(p[1], true)
	t.wakeR, t.wakeW = p[0], p[1]

	if max(fd, p[0]) >= int(unsafe.Sizeof(syscall.FdSet{}))*8 {
		err = errors.New("ktui: too many open files for select")
	} else {
		err = t.enter()
	}
	if err != nil {
		syscall.Close(p[0])
		syscall.Close(p[1])
		return nil, err
	}

	t.signals = make(chan os.Signal, 8)
	signal.Notify(t.signals, syscall.SIGWINCH, syscall.SIGCONT,
		syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go t.watch(t.signals)
	return t, nil
}

func (t *Term) watch(signals <-chan os.Signal) {
	for sig := range signals {
		t.mu.Lock()
		switch {
		case sig == syscall.SIGWINCH:
			t.resized = true
		case sig == syscall.SIGCONT:
			t.resumed = !t.paused
		case sig == syscall.SIGINT && t.paused:
			// Meant for the program that has the terminal now.
		default:
			t.quit = true
		}
		t.wake()
		t.mu.Unlock()
	}
}

// wake interrupts the select in Poll. t.mu must be locked. If the pipe is full
// Poll is going to notice anyway.
func (t *Term) wake() {
	if !t.closed {
		syscall.Write(t.wakeW, []byte{0})
	}
}

// enter puts the terminal in full-screen mode.
func (t *Term) enter() error {
	raw := t.saved
	raw.Iflag &^= syscall.BRKINT | syscall.ICRNL | syscall.INLCR | syscall.IGNCR |
		syscall.INPCK | syscall.ISTRIP | syscall.IXON | syscall.PARMRK
	raw.Oflag &^= syscall.OPOST
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.IEXTEN | syscall.ISIG
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0
	_, set := termiosRequests()
	if err := ioctl(t.fd, set, unsafe.Pointer(&raw)); err != nil {
		return os.NewSyscallError("ioctl", err)
	}
	seq := enterSeq
	if t.opt.Mouse {
		seq += mouseOn
	}
	if err := t.write([]byte(seq)); err != nil {
		return err
	}
	t.fit()
	return nil
}

// leave restores the terminal, dropping input that was not read.
func (t *Term) leave() error {
	seq := leaveSeq
	if t.opt.Mouse {
		seq = mouseOff + seq
	}
	if t.shape != CursorDefault {
		seq = "\x1b[0 q" + seq
	}
	err := t.write([]byte(seq))
	_, set := termiosRequests()
	if e := ioctl(t.fd, set, unsafe.Pointer(&t.saved)); e != nil && err == nil {
		err = os.NewSyscallError("ioctl", e)
	}
	return err
}

// fit adapts the screen to the size of the terminal.
func (t *Term) fit() {
	var ws struct{ rows, cols, xpixel, ypixel uint16 }
	if ioctl(t.fd, syscall.TIOCGWINSZ, unsafe.Pointer(&ws)) != nil || ws.rows == 0 || ws.cols == 0 {
		ws.rows, ws.cols = 24, 80
	}
	t.Resize(int(ws.cols), int(ws.rows))
}

// Close restores the terminal. Calling it again does nothing.
func (t *Term) Close() error {
	t.mu.Lock()
	closed := t.closed
	t.closed = true
	t.mu.Unlock()
	if closed {
		return nil
	}
	signal.Stop(t.signals)
	close(t.signals)
	err := t.leave()
	syscall.Close(t.wakeR)
	syscall.Close(t.wakeW)
	syscall.Close(t.fd)
	return err
}

// Pause gives the terminal back while fn runs, for example to start an editor.
func (t *Term) Pause(fn func()) error {
	t.setPaused(true)
	defer t.setPaused(false)
	if err := t.leave(); err != nil {
		return err
	}
	fn()
	return t.enter()
}

func (t *Term) setPaused(on bool) {
	t.mu.Lock()
	t.paused = on
	t.mu.Unlock()
}

// Suspend stops the process like Ctrl+Z does in other programs, until the user
// brings it back to the foreground.
func (t *Term) Suspend() error {
	cont := make(chan os.Signal, 1)
	signal.Notify(cont, syscall.SIGCONT)
	defer signal.Stop(cont)
	return t.Pause(func() {
		syscall.Kill(0, syscall.SIGTSTP)
		select {
		case <-cont:
		case <-time.After(100 * time.Millisecond):
			// The kernel ignores the signal if there is no shell to
			// return to.
		}
	})
}

// Post queues data to be delivered as an EventUser. It never blocks and may be
// called from any goroutine, even after Close.
func (t *Term) Post(data any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.posts = append(t.posts, data)
	if len(t.posts) == 1 {
		t.wake()
	}
}

// Flush brings the terminal up to date with what has been drawn, in one write.
func (t *Term) Flush() error {
	t.out = t.Render(t.out[:0])
	return t.write(t.out)
}

// Copy puts text on the system clipboard, if the terminal allows it (OSC 52).
func (t *Term) Copy(text string) error {
	return t.write([]byte("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\a"))
}

// Run is the main loop: it draws a frame, waits for events, passes them to
// handle, and repeats until handle returns false. Draw is given a blank view of
// the whole screen every time. If events arrive faster than frames can be
// drawn, several are handled per frame.
//
// Run closes t before returning, also when draw or handle panics. It returns
// [ErrTerminated] after an EventQuit, whatever handle says to it.
func (t *Term) Run(draw func(v View), handle func(ev Event) bool) error {
	defer t.Close()
	for {
		t.Clear()
		draw(t.View())
		if err := t.Flush(); err != nil {
			return err
		}
		ev, ok := t.Poll(-1)
		for start := time.Now(); ok; ev, ok = t.Poll(0) {
			more := handle(ev)
			if ev.Kind == EventQuit {
				return ErrTerminated
			}
			if !more {
				return t.Close()
			}
			if time.Since(start) > frameTime {
				break
			}
		}
	}
}

// Poll returns the next event, waiting for it up to the given time, or forever
// if wait is negative. It reports false if there was none. Use it for programs
// that need their own main loop instead of Run.
func (t *Term) Poll(wait time.Duration) (Event, bool) {
	start := time.Now()
	for now, waited := start, false; ; now, waited = time.Now(), true {
		if ev, ok := t.ready(now); ok {
			return ev, true
		}
		left := wait
		if wait >= 0 {
			if left -= now.Sub(start); left <= 0 {
				if waited {
					return Event{}, false
				}
				left = 0
			}
		}
		t.wait(now, left)
	}
}

// ready returns the next event that is available without waiting.
func (t *Term) ready(now time.Time) (Event, bool) {
	if t.done {
		return Event{Kind: EventQuit}, true
	}
	if ev, ok := t.dec.next(t.dec.partial() && now.After(t.stale)); ok {
		return ev, true
	}
	if t.opt.Tick > 0 && now.Sub(t.ticked) >= t.opt.Tick {
		t.ticked = now
		return Event{Kind: EventTick}, true
	}
	if t.refit {
		t.refit = false
		t.fit()
		return Event{Kind: EventResize, X: t.W, Y: t.H}, true
	}
	if len(t.batch) > 0 {
		data := t.batch[0]
		t.batch[0] = nil
		t.batch = t.batch[1:]
		return Event{Kind: EventUser, Data: data}, true
	}
	return Event{}, false
}

// wait sleeps until there may be something for ready to return, at most for d
// unless that is negative. All blocking happens here, in a single select.
func (t *Term) wait(now time.Time, d time.Duration) {
	atMost := func(m time.Duration) {
		if m = max(m, 0); d < 0 || m < d {
			d = m
		}
	}
	if t.dec.partial() {
		atMost(t.stale.Sub(now) + 1)
	}
	if t.opt.Tick > 0 {
		atMost(t.opt.Tick - now.Sub(t.ticked))
	}

	var set syscall.FdSet
	const word = int(unsafe.Sizeof(set.Bits[0])) * 8
	set.Bits[t.fd/word] |= 1 << (t.fd % word)
	set.Bits[t.wakeR/word] |= 1 << (t.wakeR % word)
	var timeout *syscall.Timeval
	if d >= 0 {
		tv := syscall.NsecToTimeval(int64(d + 999)) // round up to microseconds
		timeout = &tv
	}
	if err := sysSelect(max(t.fd, t.wakeR)+1, &set, timeout); err != nil {
		t.done = err != syscall.EINTR
		return
	}

	var buf [4096]byte
	if set.Bits[t.fd/word]&(1<<(t.fd%word)) != 0 {
		n, err := syscall.Read(t.fd, buf[:])
		switch {
		case n > 0:
			t.dec.feed(buf[:n])
			t.stale = time.Now().Add(escDelay)
		case err != syscall.EINTR && err != syscall.EAGAIN:
			t.done = true // end of file: the terminal is gone
		}
	}
	if set.Bits[t.wakeR/word]&(1<<(t.wakeR%word)) == 0 {
		return
	}
	for {
		if n, _ := syscall.Read(t.wakeR, buf[:]); n < len(buf) {
			break
		}
	}
	t.mu.Lock()
	t.batch, t.posts = t.posts, nil
	t.refit = t.refit || t.resized || t.resumed
	t.done = t.done || t.quit
	resumed := t.resumed
	t.resized, t.resumed = false, false
	t.mu.Unlock()
	if resumed && !t.done {
		// We were stopped and the shell has been using the terminal.
		t.write([]byte("\x1b[<u"))
		t.done = t.enter() != nil
	}
}

func (t *Term) write(b []byte) error {
	for len(b) > 0 {
		n, err := syscall.Write(t.fd, b)
		if n > 0 {
			b = b[n:]
		}
		if err != nil && err != syscall.EINTR {
			return os.NewSyscallError("write", err)
		}
	}
	return nil
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
		switch e {
		case 0:
			return nil
		case syscall.EINTR:
			continue
		}
		return e
	}
}

// detectColors guesses the capabilities of the terminal from the environment.
func detectColors(getenv func(string) (string, bool)) Colors {
	if v, _ := getenv("NO_COLOR"); v != "" {
		return NoColor
	}
	switch v, _ := getenv("COLORTERM"); v {
	case "truecolor", "24bit":
		return TrueColor
	}
	term, _ := getenv("TERM")
	switch term {
	case "", "dumb", "vt100", "vt220":
		return NoColor
	case "linux":
		return Colors16
	}
	for _, name := range []string{"direct", "kitty", "ghostty", "alacritty", "wezterm", "foot"} {
		if strings.Contains(term, name) {
			return TrueColor
		}
	}
	return Colors256
}
