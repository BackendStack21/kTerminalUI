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
// process was asked to terminate by a signal. If the program is stuck, the same
// signal a second later terminates it the hard way.
var ErrTerminated = errors.New("ktui: terminated")

const (
	// escDelay is how long to wait for the rest of an escape sequence before
	// concluding that the user pressed Esc.
	escDelay = 50 * time.Millisecond

	// pasteDelay is how long a paste may be silent before we have doubts.
	pasteDelay = time.Second

	// pauseEnd is how long signals sent during Pause may take to arrive.
	pauseEnd = 100 * time.Millisecond

	// frameTime bounds how long Run handles events before drawing.
	frameTime = 16 * time.Millisecond
)

// Alternate screen, no auto-wrap, bracketed paste, grapheme clustering, kitty
// keyboard protocol levels 1 and 4. Some terminals have grapheme clustering turned
// on by default, so save (s) and restore (r) that. Terminals ignore what they do
// not know.
const (
	enterSeq   = "\x1b[?1049h\x1b[?7l\x1b[?2004h\x1b[?2027s\x1b[?2027h\x1b[>5u"
	leaveSeq   = wipeSeq + restoreSeq + "\x1b[?2004l\x1b[?7h\x1b[0m\x1b[?25h\x1b[?1049l"
	wipeSeq    = "\x1b[?2026l\x1b[r\x1b[0m\x1b[H\x1b[J" // so that nobody can look at the last frame
	restoreSeq = "\x1b[<u\x1b[?2027l\x1b[?2027r"        // what enterSeq pushed and saved
	mouseOn    = "\x1b[?1000h\x1b[?1002h\x1b[?1006h"
	mouseOff   = "\x1b[?1006l\x1b[?1002l\x1b[?1000l"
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

	turn int  // the kind of the last event that was not input
	raw  bool // the terminal is in full-screen mode, or on the way there

	wakeR, wakeW int
	signals      chan os.Signal

	mu      sync.Mutex // protects the rest
	posts   []any
	resized bool
	resumed bool
	quit    time.Time // when a signal asked for it first
	paused  bool
	back    time.Time // when paused changed
	ours    bool      // the settings of the terminal are, or may be, ours
	shown   bool      // so is the screen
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
		syscall.Close(p[0])
		syscall.Close(p[1])
		return nil, err
	}

	t.signals = make(chan os.Signal, 8)
	signal.Notify(t.signals, syscall.SIGWINCH, syscall.SIGCONT,
		syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go t.watch(t.signals)
	if err := t.enter(); err != nil {
		t.release()
		return nil, err
	}
	return t, nil
}

func (t *Term) watch(signals <-chan os.Signal) {
	for sig := range signals {
		t.mu.Lock()
		switch {
		case sig == syscall.SIGWINCH:
			t.resized = true
		case (sig == syscall.SIGCONT || sig == syscall.SIGINT) && (t.paused || time.Since(t.back) < pauseEnd):
			// SIGCONT is taken care of by Suspend, and SIGINT is meant for the
			// program that has the terminal. Our own Ctrl+C is a key.
		case sig == syscall.SIGCONT:
			t.resumed = true
		case t.quit.IsZero():
			t.quit = time.Now()
		case time.Since(t.quit) > time.Second:
			// The program did not react, perhaps because the terminal does
			// not accept output. Do what the signal does by default.
			if t.ours && !t.closed {
				t.abandon()
			}
			signal.Reset(sig)
			syscall.Kill(os.Getpid(), sig.(syscall.Signal))
		}
		t.wake()
		t.mu.Unlock()
	}
}

// abandon restores the terminal as far as that is possible without waiting for it,
// or for the goroutine that uses it. t.mu must be locked.
func (t *Term) abandon() {
	if t.background() {
		return
	}
	done, shown := make(chan struct{}), t.shown
	go func() {
		defer close(done)
		_, set := termiosRequests()
		ioctl(t.fd, set-termiosNow, unsafe.Pointer(&t.saved))
		seq := "\x1b[0 q" + mouseOff + leaveSeq
		if !shown { // do not wipe the screen of the shell
			seq = strings.Replace(seq, wipeSeq, "", 1)
		}
		syscall.Write(t.fd, []byte(seq))
	}()
	select {
	case <-done:
	case <-time.After(pauseEnd):
	}
}

// wake interrupts the select in Poll. t.mu must be locked. If the pipe is full
// Poll is going to notice anyway.
func (t *Term) wake() {
	if !t.closed {
		syscall.Write(t.wakeW, []byte{0})
	}
}

// enter puts the terminal in full-screen mode, dropping input that was not read.
func (t *Term) enter() error {
	// If another job has the terminal, changing its settings would get us stopped
	// inside of the system call, where not even a signal could make us return.
	// So stop here instead, but take time to notice the signal that comes with
	// being continued. If stopping does not work there is no job control.
	for i := 1; ; i++ {
		t.mu.Lock()
		quit := !t.quit.IsZero()
		t.mu.Unlock()
		if quit {
			t.done = true
			return ErrTerminated
		}
		if i > 100 || !t.background() {
			break
		}
		if i%50 == 0 {
			syscall.Kill(0, syscall.SIGTTOU)
		}
		time.Sleep(pauseEnd / 5)
	}
	pasting := t.raw && t.dec.pasting
	if t.raw { // we were just stopped and continued
		t.write([]byte("\x1b[0 q" + restoreSeq)) // since enterSeq saves again
	}
	t.setOurs(true, false)
	if !pasting {
		t.dec = decoder{}
	} else {
		// The end of it may be among what is dropped, but if it is not, the
		// rest must not be taken for typing.
		t.dec.doubt = true
		t.stale = time.Now().Add(pasteDelay)
	}
	raw := t.saved
	raw.Iflag &^= syscall.BRKINT | syscall.ICRNL | syscall.INLCR | syscall.IGNCR |
		syscall.INPCK | syscall.ISTRIP | syscall.IXON | syscall.PARMRK
	raw.Oflag &^= syscall.OPOST
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.IEXTEN | syscall.ISIG
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0
	_, set := termiosRequests()
	switch err := ioctl(t.fd, set, unsafe.Pointer(&raw)); err {
	case nil:
	case syscall.EIO, syscall.ENXIO: // it was closed during Pause
		t.done = true
		return ErrTerminated
	default:
		return os.NewSyscallError("ioctl", err)
	}
	t.raw = true
	seq := enterSeq
	if t.opt.Mouse {
		seq += mouseOn
	}
	if err := t.write([]byte(seq)); err != nil {
		return err
	}
	t.setOurs(true, true)
	t.shape = CursorDefault
	w, h := t.W, t.H
	t.fit()
	if w > 0 && (w != t.W || h != t.H) {
		t.refit = true // tell the program
	}
	return nil
}

// background reports whether another job has the terminal.
func (t *Term) background() bool {
	var group int32
	err := ioctl(t.fd, syscall.TIOCGPGRP, unsafe.Pointer(&group))
	return err == nil && group > 0 && int(group) != syscall.Getpgrp()
}

func (t *Term) setOurs(on, shown bool) {
	t.mu.Lock()
	t.ours, t.shown = on, shown
	t.mu.Unlock()
}

// leave restores the terminal.
func (t *Term) leave() error {
	if !t.raw {
		return nil
	}
	t.raw = false
	defer t.setOurs(false, false)
	seq := leaveSeq
	if t.opt.Mouse {
		seq = mouseOff + seq
	}
	if t.shape != CursorDefault {
		seq = "\x1b[0 q" + seq
	}
	err := t.write([]byte(seq))
	t.setOurs(true, false)
	if t.background() {
		return err // the settings are those of another job now
	}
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
	// Whoever is at the other end of a connection can claim any size.
	const most = 1 << 20 // cells, which take 32 MB
	t.Resize(int(ws.cols), min(int(ws.rows), most/int(ws.cols)))
}

// Close restores the terminal. Calling it again does nothing.
func (t *Term) Close() error {
	if t.closed {
		return nil
	}
	err := t.leave()
	t.done = true
	t.release()
	syscall.Close(t.fd)
	return err
}

func (t *Term) release() {
	signal.Stop(t.signals)
	close(t.signals)
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	syscall.Close(t.wakeR)
	syscall.Close(t.wakeW)
}

// Pause gives the terminal back while fn runs, for example to start an editor.
// Input that was not read yet may be lost. It returns [ErrTerminated] if the program
// has to quit instead of coming back.
func (t *Term) Pause(fn func()) error {
	if t.paused {
		fn()
		return nil
	}
	// SIGQUIT makes Go programs crash. Like SIGINT it is meant for the program
	// that has the terminal.
	quits := make(chan os.Signal, 1)
	signal.Notify(quits, syscall.SIGQUIT)
	defer time.AfterFunc(pauseEnd, func() { signal.Stop(quits) })
	t.setPaused(true)
	defer t.setPaused(false)
	if err := t.leave(); err != nil {
		return err
	}
	fn()
	if t.closed {
		return nil
	}
	return t.enter()
}

func (t *Term) setPaused(on bool) {
	t.mu.Lock()
	t.paused, t.back = on, time.Now()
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

// Flush brings the terminal up to date with what has been drawn, in one write. During
// Pause it does nothing.
func (t *Term) Flush() error {
	if !t.raw && !t.closed {
		return nil
	}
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
// [ErrTerminated] after an EventQuit, whatever handle says to it. If one of them
// closes t, that is as good as handle returning false.
func (t *Term) Run(draw func(v View), handle func(ev Event) bool) error {
	defer t.Close()
	for {
		t.Clear()
		draw(t.View())
		if t.closed {
			return nil
		}
		if err := t.Flush(); err != nil && err != ErrTerminated { // Poll knows, too
			return err
		}
		ev, ok := t.Poll(-1)
		for start := time.Now(); ok; ev, ok = t.Poll(0) {
			more := handle(ev)
			if ev.Kind == EventQuit {
				return ErrTerminated
			}
			if !more || t.closed {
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
	start, last := time.Now(), false
	for now := start; ; {
		if t.done {
			return Event{Kind: EventQuit}, true
		}
		if ev, ok := t.dec.next(false); ok {
			if ev.Kind == EventMouse {
				ev.X, ev.Y = min(ev.X, t.W-1), min(ev.Y, t.H-1)
			}
			return ev, true
		}
		// Out of input. Look for more whatever the time is, since the program
		// may have been too busy to do so earlier, and then let others have
		// their turn before going on with what came in.
		before, left := now, wait
		if wait >= 0 {
			left = max(wait-now.Sub(start), 0)
		}
		read := t.wait(now, left)
		now = time.Now()
		if t.done {
			continue
		}
		if !read && t.dec.partial() && !before.Before(t.stale) {
			if ev, ok := t.dec.next(true); ok {
				return ev, true
			}
		}
		if ev, ok := t.other(now); ok {
			return ev, true
		}
		if left == 0 {
			if !read || last {
				return Event{}, false
			}
			last = true // see whether that completes an event
		}
	}
}

// other returns the next event that is not input. The kinds take turns, so that a
// program that does not keep up with one still gets the others.
func (t *Term) other(now time.Time) (Event, bool) {
	for i := 0; i < 3; i++ {
		t.turn = (t.turn + 1) % 3
		switch {
		case t.turn == 0 && t.opt.Tick > 0 && now.Sub(t.ticked) >= t.opt.Tick:
			t.ticked = now
			return Event{Kind: EventTick}, true
		case t.turn == 1 && t.refit:
			t.refit = false
			t.fit()
			return Event{Kind: EventResize, X: t.W, Y: t.H}, true
		case t.turn == 2 && len(t.batch) > 0:
			data := t.batch[0]
			t.batch[0] = nil
			t.batch = t.batch[1:]
			return Event{Kind: EventUser, Data: data}, true
		}
	}
	return Event{}, false
}

// wait sleeps until there may be an event, at most for d unless that is negative,
// and reports whether there was input. All blocking happens here, in a single
// select.
func (t *Term) wait(now time.Time, d time.Duration) (read bool) {
	atMost := func(m time.Duration) {
		if m = max(m, 0); d < 0 || m < d {
			d = m
		}
	}
	atMost(time.Hour) // systems limit it in various ways, and Poll loops
	if t.dec.partial() {
		atMost(t.stale.Sub(now))
	}
	if t.opt.Tick > 0 {
		atMost(t.opt.Tick - now.Sub(t.ticked))
	}
	if t.refit || len(t.batch) > 0 {
		d = 0
	}

	var set syscall.FdSet
	const word = int(unsafe.Sizeof(set.Bits[0])) * 8
	set.Bits[t.fd/word] |= 1 << (t.fd % word)
	set.Bits[t.wakeR/word] |= 1 << (t.wakeR % word)
	timeout := syscall.NsecToTimeval(int64(d)) // rounds up to microseconds
	if err := sysSelect(max(t.fd, t.wakeR)+1, &set, &timeout); err != nil {
		t.done = err != syscall.EINTR
		return true // or rather, maybe
	}

	var buf [4096]byte
	if set.Bits[t.fd/word]&(1<<(t.fd%word)) != 0 {
		n, err := syscall.Read(t.fd, buf[:])
		switch {
		case n > 0:
			read = true
			if t.dec.pasting && time.Since(t.stale) > pasteDelay {
				// If someone presses Ctrl+C, the keyboard seems to be dead
				// because the terminal never ended a paste. Silence alone
				// does not end it, or else what is pasted over a slow
				// connection could turn into key presses.
				if ev, k := parse(buf[:n], true); k == n && ev.Key == Ctrl|'c' {
					t.dec.feed([]byte(pasteEnd))
				}
			}
			t.dec.feed(buf[:n])
			t.stale = time.Now().Add(escDelay)
			if t.dec.doubt {
				t.stale = time.Now().Add(pasteDelay)
			}
		case err != syscall.EINTR && err != syscall.EAGAIN:
			t.done = true // end of file: the terminal is gone
		}
	}
	if set.Bits[t.wakeR/word]&(1<<(t.wakeR%word)) == 0 {
		return read
	}
	for {
		if n, _ := syscall.Read(t.wakeR, buf[:]); n < len(buf) {
			break
		}
	}
	t.mu.Lock()
	if len(t.batch) == 0 {
		t.batch, t.posts = t.posts, nil
	} else {
		t.batch, t.posts = append(t.batch, t.posts...), nil
	}
	t.refit = t.refit || t.resized || t.resumed
	t.done = t.done || !t.quit.IsZero()
	resumed := t.resumed
	t.resized, t.resumed = false, false
	t.mu.Unlock()
	if resumed && !t.done {
		// We were stopped and the shell has been using the terminal.
		t.done = t.enter() != nil
	}
	return read
}

func (t *Term) write(b []byte) error {
	if t.closed {
		return ErrTerminated // the descriptor may be someone else's by now
	}
	for len(b) > 0 {
		n, err := syscall.Write(t.fd, b)
		if n > 0 {
			b = b[n:]
		}
		switch err {
		case nil, syscall.EINTR:
		case syscall.EIO, syscall.ENXIO:
			t.done = true
			return ErrTerminated
		default:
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
