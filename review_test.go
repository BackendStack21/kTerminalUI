package ktui

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

// Regression tests for what adversarial reviews have found.

func TestCtrlCEndsLostPaste(t *testing.T) {
	for _, key := range []string{"\x03", "\x1b[99;5u", "\x1b[1089::99;5u", "\x1b[99;69u", "\x1b[27;5;99~"} {
		p := newPTY(t)
		term := p.open(Options{})
		p.typed("\x1b[200~abc")
		got := make(chan Event, 1)
		go func() { ev, _ := term.Poll(-1); got <- ev }() // blocks, as Run does
		time.Sleep(pasteDelay + escDelay + 100*time.Millisecond)
		p.typed(key)
		select {
		case ev := <-got:
			if ev.Kind != EventPaste || ev.Text != "abc" {
				t.Errorf("%q: got %+v", key, ev)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%q is ignored", key)
		}
	}
}

func TestEscBeforeSequence(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b\x1b[<65;1;1M":           "esc wheel-down",
		"\x1b\x1b[?1;2c":              "esc",
		"\x1b\x1b[200~x\x1b[201~":     "esc paste",
		"\x1b\x1b[A":                  "alt+up",
		"\x1b\x1b[1;5A":               "esc ctrl+up",
		"\x1b\x1b]11;rgb:0/0/0\a":     "esc",
		"\x1b]5abc\r":                 "alt+] 5 a b c enter", // not a reply, someone types
		"\x1bP1hello\r\x03":           "alt+P 1 h e l l o enter ctrl+c",
		"\x1b]11;rgb:0/0/0\x1b\\q":    "q",
		"\x1b]11;rgb:0/0/0\x1b\\\x03": "ctrl+c",
	} {
		d := &decoder{}
		d.feed([]byte(in))
		var got []string
		for _, final := range []bool{false, true} {
			for {
				ev, ok := d.next(final)
				if !ok {
					break
				}
				if ev.Kind == EventPaste {
					got = append(got, "paste")
				} else {
					got = append(got, ev.Key.String())
				}
			}
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q: got %q, want %q", in, s, want)
		}
	}
}

// Modes have to be as before, also after being stopped and continued from outside.
func TestModesRestored(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{})
	term.Cursor = CursorBar
	term.Clear()
	term.View().Cursor(0, 0)
	term.Flush()
	term.Clear()
	term.Cursor = CursorDefault
	term.Flush() // it is hidden, so there is no need to tell the terminal yet
	syscall.Kill(os.Getpid(), syscall.SIGCONT)
	collect(term)
	term.Close()
	p.expect(leaveSeq)
	p.mu.Lock()
	defer p.mu.Unlock()
	mode, saved := false, false // a terminal with a single place to save it to
	out := p.out.String()
	for _, f := range strings.SplitAfter(out, "\x1b[?2027")[1:] {
		switch f[0] {
		case 's':
			saved = mode
		case 'r':
			mode = saved
		default:
			mode = f[0] == 'h'
		}
	}
	if mode {
		t.Error("mode 2027 was off before, and is left on")
	}
	if i := strings.LastIndex(out, " q"); i < 1 || out[i-1] != '0' {
		t.Error("the cursor is left in another shape")
	}
}

func TestTerminatedDuringPause(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{})
	err := term.Pause(func() {
		syscall.Kill(os.Getpid(), syscall.SIGTERM)
		time.Sleep(50 * time.Millisecond)
	})
	if err != ErrTerminated {
		t.Error(err)
	}
	p = newPTY(t)
	term = p.open(Options{})
	if err := term.Run(func(View) { term.Close() }, func(ev Event) bool { t.Errorf("got %+v", ev); return false }); err != nil {
		t.Error(err)
	}
}

func TestStuckChild(t *testing.T) {
	mode := os.Getenv("KTUI_STUCK")
	if mode == "" {
		t.Skip("run by TestStuckMore")
	}
	term, err := Open(Options{})
	if err != nil {
		os.Exit(1)
	}
	term.Run(func(v View) {
		v.Print(0, 0, Style{}, "child is up")
		term.Cursor = CursorBar
		v.Cursor(0, 0)
	}, func(Event) bool {
		if mode == "block" {
			select {}
		}
		// Fill the buffer of the terminal, so that Pause cannot write to it.
		syscall.SetNonblock(term.fd, true)
		for i := 0; i < 10; i++ {
			for n := 1 << 16; n > 0; n /= 2 {
				for k := 0; k < 100; k++ {
					if _, err := syscall.Write(term.fd, make([]byte, n)); err != nil {
						break
					}
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		syscall.SetNonblock(term.fd, false)
		term.Pause(func() {})
		return true
	})
	os.Exit(3)
}

// The second signal kills a program that hangs, and leaves the terminal as it was.
func TestStuckMore(t *testing.T) {
	signal.Ignore(syscall.SIGTTOU)
	defer signal.Reset(syscall.SIGTTOU)
	for _, mode := range []string{"block", "pause"} {
		p := newPTY(t)
		before := p.termios()
		cmd := exec.Command(os.Args[0], "-test.run=^TestStuckChild$")
		cmd.Env = append(os.Environ(), "KTUI_STUCK="+mode)
		cmd.ExtraFiles = []*os.File{os.NewFile(uintptr(p.slave), "tty")}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer cmd.Process.Kill()
		p.expect("child is up")
		if mode == "pause" {
			close(p.stop) // the terminal stops reading
			<-p.stopped
		}
		p.typed("p")
		time.Sleep(700 * time.Millisecond)
		cmd.Process.Signal(syscall.SIGTERM)
		time.Sleep(1200 * time.Millisecond)
		cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan bool)
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			if runtime.GOOS == "linux" {
				t.Fatal(mode, "still alive")
			}
			// Elsewhere what was written has to go out before a process may
			// end, however it does. Close the terminal.
			syscall.Close(p.master)
			<-done
		}
		if got := cmd.ProcessState.Sys().(syscall.WaitStatus); got.Signal() != syscall.SIGTERM {
			t.Error(mode, cmd.ProcessState)
		}
		if runtime.GOOS == "linux" && p.termios() != before { // others take it away
			t.Error(mode, "the terminal is still in raw mode")
		}
		if mode == "block" {
			p.expect("\x1b[0 q" + mouseOff + leaveSeq)
		}
	}
}

// Events that are already there take no time.
func TestPostThroughput(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{})
	const n = 5000
	best := time.Hour
	for try := 0; try < 3; try++ {
		for i := 0; i < n; i++ {
			term.Post(i)
		}
		start := time.Now()
		for got := 0; got < n; {
			if ev, ok := term.Poll(0); ok && ev.Kind == EventUser {
				got++
			}
		}
		best = min(best, time.Since(start)/n)
	}
	if best > 30*time.Microsecond {
		t.Errorf("%v for each event", best)
	}
}

func TestScrollBelowStatus(t *testing.T) {
	size := func(status int) int {
		s := NewScreen(120, 40)
		var out []byte
		for f := 0; f < 3; f++ {
			s.Clear()
			v := s.View()
			for i := 0; i < status; i++ {
				v.CutTop(1).Print(0, 0, Style{}, fmt.Sprintf("load %d", 100*i+f))
			}
			for y := 0; y < v.H; y++ {
				v.Print(0, y, Style{}, strings.Repeat(fmt.Sprintf("line %d ", f+y), 12))
			}
			out = s.Render(out[:0])
		}
		return len(out)
	}
	if one, four := size(1), size(4); four > 2*one {
		t.Errorf("%d bytes with one line of status, %d with four", one, four)
	}
}

func TestManyClusters(t *testing.T) {
	s := NewScreen(300, 20)
	for f := 0; f < 5; f++ {
		s.Clear()
		for i := 0; i < 4200; i++ {
			s.View().Print(i%300, i/300, Style{}, string([]rune{'a' + rune(i%26), 0x300 + rune(i/26%100), 0x300 + rune(i/2600)}))
		}
		if n := len(s.Render(nil)); f > 0 && n > 0 {
			t.Errorf("frame %d: nothing changed, but Render returns %d bytes", f, n)
		}
	}
	s = NewScreen(5, 1)
	for i := 0; i < 5000; i++ {
		s.View().Print(-2, 0, Style{}, string([]rune{'中', 0x300 + rune(i%100), 0x300 + rune(i/100)}))
	}
	if n := len(s.clusters); n > 0 {
		t.Errorf("%d clusters are kept that were never on the screen", n)
	}
}

func TestUnsettled(t *testing.T) {
	// Terminals disagree on the width of these.
	for _, r := range "\u0600\u06dd㇤㉈\uff9e\u302e\u3097" {
		s := NewScreen(20, 1)
		s.View().Print(0, 0, Style{}, "a"+string(r)+"b")
		if out := string(s.Render(nil)); !strings.Contains(out, "a\x1b[") || !strings.Contains(out, "Hb") {
			t.Errorf("%U: %q", r, out)
		}
	}
	// These join what comes before, unless the cursor was moved.
	s := NewScreen(20, 1)
	s.View().Print(0, 0, Style{}, "a\u0903b")
	if out := string(s.Render(nil)); !strings.Contains(out, "a\x1b[1;2H\u0903\x1b[1;3Hb") {
		t.Errorf("%q", out)
	}
}

func TestCRLF(t *testing.T) {
	ta := TextArea{Text: "a\r\nb", Pos: 2} // between CR and LF
	ta.Handle(key('x'))
	if ta.Text != "ax\r\nb" {
		t.Errorf("%q", ta.Text)
	}
	e := editor{anchor: -1, limit: 2}
	if e.insert("a\r\nb"); e.text != "a" {
		t.Errorf("%q", e.text)
	}
	var a, b lines
	a.layout("中\r\nx", 1)
	b.layout("中\nx", 1)
	if len(a.at) != len(b.at) {
		t.Errorf("%d rows, not %d", len(a.at), len(b.at))
	}
}

func TestWordsOfClusters(t *testing.T) {
	for _, s := range []string{"a #\ufe0f\u20e3", "a ©\ufe0f", "a -\u0301"} {
		ta := TextArea{Text: s, Pos: len(s)}
		if ta.Handle(key(Ctrl | 'w')); ta.Text != "a " {
			t.Errorf("%q becomes %q", s, ta.Text)
		}
	}
}

func TestInputSet(t *testing.T) {
	in := Input{Limit: 3}
	if in.Set("a\nbcd"); in.Text != "a b" || in.Pos != 3 {
		t.Errorf("%q %d", in.Text, in.Pos)
	}
	in = Input{Mask: -1}
	in.Set("secret")
	in.Draw(NewScreen(20, 1).View(), true)
	in.Handle(Event{Kind: EventMouse, Key: MouseLeft, X: 2})
	if in.Pos != 6 {
		t.Error("an invisible cursor is in the middle")
	}
}

func TestSpansOncePerLine(t *testing.T) {
	calls := map[int]int{}
	p := Viewport{Wrap: true, Top: 3, Spans: func(l int) []Span { calls[l]++; return nil }}
	p.Draw(NewScreen(80, 40).View(), strings.Repeat("minified ", 100)+strings.Repeat("\nx", 5))
	if len(calls) != 6 {
		t.Error(calls)
	}
	for l, n := range calls {
		if n > 1 {
			t.Errorf("called %d times for line %d", n, l)
		}
	}
}

func TestTreeClicks(t *testing.T) {
	a := &Node{Text: "a", Kids: []*Node{{Text: "a1"}, {Text: "a2"}}}
	b, c := &Node{Text: "b"}, &Node{Text: "c"}
	s := NewScreen(20, 10)
	var tr Tree
	tr.Draw(s.View(), []*Node{a, b, c})
	for _, ev := range []Event{{Key: MouseLeft}, {Key: MouseRelease}, {Key: MouseLeft, Y: 2}} { // all in one frame
		ev.Kind = EventMouse
		tr.Handle(ev)
	}
	if !a.Open || tr.Current() != c {
		t.Errorf("clicked on c, got %s", tr.Current().Text)
	}
	tr.Cursor = 2
	tr.Draw(s.View(), []*Node{a, b, c})
	a.Open = false
	if tr.Draw(s.View(), []*Node{b, a, c}); tr.Current() != a {
		t.Errorf("the cursor was in a, now it is on %s", tr.Current().Text)
	}
}

func TestFilePickerPath(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(a, "only-in-a"), nil, 0o600)
	f := FilePicker{Dir: a}
	f.Draw(NewScreen(20, 5).View())
	f.Dir = b
	if p := f.Path(); p != "" {
		t.Error(p)
	}
}

func TestIndexedColours(t *testing.T) {
	for i, want := range map[uint8]Color{17: RGB(0x00005f), 52: RGB(0x5f0000), 102: RGB(0x878787), 67: RGB(0x5f87af)} {
		if got := toRGB(Index(i)); got != want {
			t.Errorf("%d: %x, not %x", i, got, want)
		}
	}
	for i := 16; i < 256; i++ {
		if c := Index(uint8(i)); to256(toRGB(c)) != c {
			t.Error(i)
		}
	}
}

func TestApart(t *testing.T) {
	for g, want := range map[string]int{"㉈\U0001171e": 3, "❤️‍🔥": 5, "🏳️‍🌈": 5, "👩‍❤️‍👩": 7, "👩‍💻": 4, "🇩🇪": 4, "❤️": 3, "☝🏽": 4} {
		if got := apart(g); got != want {
			t.Errorf("%s: %d, not %d", g, got, want)
		}
	}
}

func TestEmojiAreOneCharacter(t *testing.T) {
	for _, who := range []string{"🏃", "🚶", "🧎", "👩", "👨"} {
		for _, tone := range []string{"", "🏽"} {
			for _, sex := range []string{"", "\u200d♀\ufe0f", "\u200d♂\ufe0f"} {
				g := who + tone + sex + "\u200d➡\ufe0f" // of Unicode 15.1
				ta := TextArea{Text: "a" + g + "b", Pos: 1 + len(g)}
				if ta.Handle(key(KeyBackspace)); ta.Text != "ab" {
					t.Errorf("%+q leaves %+q", g, ta.Text)
				}
			}
		}
	}
}

func TestSuggestionAfterNoMatch(t *testing.T) {
	in := Input{Suggest: []string{"alpha", "alto"}}
	s := NewScreen(9, 1)
	for _, k := range []Key{'a', 'l', KeyDown, 'x', KeyBackspace} {
		in.Handle(key(k))
		in.Draw(s.View(), true)
	}
	if got := in.Suggestion(); got != "alpha" {
		t.Errorf("%q", got)
	}
}

func TestMaskIsReplacementCharacter(t *testing.T) {
	s := NewScreen(9, 1)
	in := Input{Text: "abc", Pos: 3, Mask: utf8.RuneError}
	if in.Draw(s.View(), true); s.String() != "���\n" || s.curX != 3 {
		t.Errorf("%q, cursor at %d", s.String(), s.curX)
	}
}

func TestMatchInsideOfCharacter(t *testing.T) {
	for _, tt := range [][2]string{{"นักกีฬา", "นี"}, {"👨\u200d👩\u200d👧 x", "👩"}, {"🇦🇧 x", "🇧"}, {"👍🏽 x", "🏽x"}, {"e\u0301a", "\u0301a"}} {
		a, b := NewScreen(12, 1), NewScreen(12, 1)
		x := a.View().Print(0, 0, Style{}, tt[0])
		y := b.View().PrintMatch(0, 0, Style{}, Style{Attr: Bold}, tt[0], tt[1])
		if x != y || a.String() != b.String() {
			t.Errorf("%q ends at %d, not %d: %q", tt[0], y, x, b.String())
		}
		if !slices.ContainsFunc(b.back, func(c cell) bool { return c.Attr == Bold }) {
			t.Errorf("%q: no match is shown", tt[0])
		}
	}
}

func TestFilesDoNotLookAlike(t *testing.T) {
	seen := map[string]string{}
	for _, name := range []string{"a", "a\r", "a b", "a\nb", "a    b", "a  b", "x y", "x\u2800y"} {
		s := NewScreen(20, 1)
		s.View().Print(0, 0, Style{}, reveal(name)+"|")
		if other, ok := seen[s.String()]; ok {
			t.Errorf("%q looks like %q", name, other)
		}
		seen[s.String()] = name
	}
}

func TestParentOfLink(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"real/sub", "work"} {
		if err := os.MkdirAll(dir+"/"+d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(dir+"/real/f", nil, 0o644)
	if err := os.Symlink("../real/sub", dir+"/work/link"); err != nil {
		t.Fatal(err)
	}
	f := FilePicker{Dir: dir + "/work/link/.."}
	if _, err := os.Lstat(f.Path()); err != nil {
		t.Error(err)
	}
}

func TestSetHalfOfFlag(t *testing.T) {
	s := NewScreen(3, 1)
	for x, r := range []rune("🇩🇪│") {
		s.View().Set(x, 0, Style{}, r)
	}
	if out := string(s.Render(nil)); s.String() != "��│\n" || strings.Contains(out, "🇩") {
		t.Errorf("%q", out)
	}
}

func TestSetIsPrint(t *testing.T) {
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if got, _, w := next(string(r)); single(r) && (got != r || w != 1) {
			t.Errorf("%U is %U with width %d in text", r, got, w)
		}
	}
}

func TestPrintFitStopsAtTheEdge(t *testing.T) {
	v := NewScreen(80, 1).View()
	text := strings.Repeat("é", 1<<20)
	start := time.Now()
	for i := 0; i < 100; i++ {
		v.PrintFit(0, 0, Style{}, text)
	}
	if d := time.Since(start); d > time.Second/4 { // it was half a second and more
		t.Errorf("took %v", d)
	}
}

func TestCtrlLettersAreLowerCase(t *testing.T) {
	for in, want := range map[string]Key{
		"\x1b[67;5u":      Ctrl | 'c',
		"\x1b[214;5u":     Ctrl | 'ö',
		"\x1b[27;6;1046~": Ctrl | Shift | 'ж',
		"\x1b[304;6u":     Ctrl | Shift | 'i',
		"\x1b[214;3u":     Alt | 'Ö',
		"\x1b[27;5;57~":   Ctrl | '9',
		"\x1b[1;5A":       Ctrl | KeyUp,
	} {
		d := decoder{}
		d.feed([]byte(in))
		if ev, _ := d.next(true); ev.Key != want {
			t.Errorf("%q is %v, not %v", in, ev.Key, want)
		}
	}
}

func TestHangupDuringPause(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{})
	if err := term.Pause(p.hangUp); err != ErrTerminated {
		t.Error(err)
	}
	if ev, ok := term.Poll(time.Second); !ok || ev.Kind != EventQuit {
		t.Errorf("%+v", ev)
	}
}

func TestNewMarksBeforeFlag(t *testing.T) {
	s := NewScreen(10, 1)
	e := newEmulator(t, 10, 1)
	e.apart = true
	for _, text := range []string{"x\u0b55\u0b55\u0b55🇩🇪", "x\u0b55🇩🇪", "é\u0b55🇩🇪🇫🇷"} {
		s.Clear()
		s.View().Print(0, 0, Style{}, text)
		e.write(string(s.Render(nil)))
		if e.text[1] != "🇩" { // where flags are not known either
			t.Errorf("%+q became %+q", text, e.text)
		}
	}
	s.Clear()
	s.View().Print(0, 0, Style{}, "é\u0b55ab")
	if out := string(s.Render(nil)); !strings.Contains(out, "é\u0b55") || !strings.Contains(out, "ab") {
		t.Errorf("%+q", out)
	}
}

func TestEmojiAfterFlagIsGone(t *testing.T) {
	s := NewScreen(10, 1)
	draw := func(text string) string {
		s.Clear()
		s.View().Print(0, 0, Style{}, text)
		return string(s.Render(nil))
	}
	draw("☝🏽🇩🇪")
	if out := draw("☝🏽ab"); !strings.Contains(out, "☝🏽") || !strings.Contains(out, "ab") {
		t.Errorf("%+q", out)
	}
	if out := draw("☝🏽ab"); strings.Contains(out, "☝") {
		t.Errorf("drawn again: %+q", out)
	}
}

func TestFlagAfterEmojiComesBack(t *testing.T) {
	s := NewScreen(10, 1)
	draw := func(text string) string {
		s.Clear()
		s.View().Print(0, 0, Style{}, text)
		return string(s.Render(nil))
	}
	draw("☝🇩🇪 x") // tmux 3.4 draws the hand over the flag
	if out := draw("a🇩🇪 x"); !strings.Contains(out, "🇩🇪") {
		t.Errorf("%+q", out)
	}
	if out := draw("a🇩🇪 x"); out != "" {
		t.Errorf("drawn again: %+q", out)
	}
}

// In tmux 3.4 a cell has room for 21 bytes, and the next mark takes another cell.
func TestMarksFitInCell(t *testing.T) {
	for _, base := range []string{"a", "é", "☝", "漢", "👍"} {
		for _, mark := range []string{"\u0301", "\u0733", "\u20dd", "\U0001e130"} {
			s := NewScreen(5, 1)
			s.View().Print(0, 0, Style{}, base+strings.Repeat(mark, 30))
			if got := strings.TrimRight(s.String(), " \n"); len(got) > 21 || len(got) < 21-len(mark) {
				t.Errorf("%d bytes in %+q", len(got), got)
			}
		}
	}
}

func TestColumnIsForgotten(t *testing.T) {
	ta := TextArea{Text: "0123456789\n0123456789", Pos: 21}
	s := NewScreen(20, 5)
	ta.Draw(s.View(), true)
	ta.Handle(key(KeyUp)) // column 10
	ta.Text, ta.Pos = "abcdefghijklmnop\nabcdefghijklmnop", 0
	ta.Draw(s.View(), true)
	ta.Handle(key(KeyDown))
	if _, c := ta.Cursor(); c != 0 {
		t.Errorf("Down went from column 0 to %d", c)
	}
	ta.Select(0, 2)
	ta.Handle(key(KeyDown))
	if _, c := ta.Cursor(); c != 2 {
		t.Errorf("after Select: from column 2 to %d", c)
	}
	ta.Handle(key(KeyUp))
	ta.Pos = 5
	ta.Handle(key(KeyDown))
	if _, c := ta.Cursor(); c != 5 {
		t.Errorf("after setting Pos: from column 5 to %d", c)
	}
}

func TestSuggestionAfterNewText(t *testing.T) {
	in := Input{Text: "al", Pos: 2, Suggest: []string{"alpha", "alto", "beta", "bison"}}
	in.Handle(key(KeyDown))
	if s := in.Suggestion(); s != "alto" {
		t.Errorf("%q", s)
	}
	in.Text, in.Pos = "b", 1
	if s := in.Suggestion(); s != "beta" {
		t.Errorf("%q", s)
	}
	in.Handle(key(KeyDown))
	if s := in.Suggestion(); s != "bison" {
		t.Errorf("%q", s)
	}
}

func TestReleaseWithModifier(t *testing.T) {
	s := NewScreen(20, 2)
	v := s.View()
	var l List
	ta := TextArea{Text: "0123456789"}
	l.Draw(v.CutLeft(10), 2, func(View, int) {})
	ta.Draw(v, true)
	send := func(k Key, x int) {
		ev := Event{Kind: EventMouse, Key: k, X: x}
		_ = l.Handle(ev) || ta.Handle(ev)
	}
	send(MouseLeft, 11)
	send(Ctrl|MouseRelease, 11)
	send(MouseLeft, 2) // begins in the list
	send(MouseDrag, 15)
	if got := ta.Selected(); got != "" {
		t.Errorf("selected %q", got)
	}
}

func TestPasteBufferIsReleased(t *testing.T) {
	d := &decoder{}
	d.feed([]byte("\x1b[200~" + strings.Repeat("x", 1<<20) + pasteEnd + "\x1b[A"))
	d.next(false)
	d.feed([]byte("b"))
	if got := decode(d, true); cap(d.buf) > 1<<16 || !strings.Contains(got, "up") {
		t.Errorf("%d bytes are kept, then %s", cap(d.buf), got)
	}
}

// The buffers of a window that shrinks are used again when it grows, and in the
// meantime clusters get other ids.
func TestResizeWithClusters(t *testing.T) {
	n := 0
	s := NewScreen(100, 60)
	frame := func() {
		s.Clear()
		for i := 0; i < s.W*s.H; i++ {
			s.View().Print(i%s.W, i/s.W, Style{}, string([]rune{'a' + rune(n%26), 0x300 + rune(n/26%100), 0x300 + rune(n/2600)}))
			n++
		}
		s.Render(nil)
	}
	for i := 0; i < 8; i++ {
		frame()
		s.Resize(80, 24)
		for k := 0; k < i; k++ {
			frame()
		}
		s.Resize(100, 60)
	}
}

func TestRxvtAlt(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b\x1bOd": "ctrl+alt+left", "\x1b\x1b[d": "alt+shift+left", "\x1b\x1b[3^": "ctrl+alt+delete",
		"\x1b\x1b[5$": "alt+shift+pgup", "\x1b\x1b[Z": "alt+shift+tab", "\x1b\x1b[1;3A": "esc alt+up",
	} {
		d := &decoder{}
		d.feed([]byte(in))
		if got := strings.Join(strings.Fields(decode(d, true)), " "); got != want {
			t.Errorf("%q: got %s, want %s", in, got, want)
		}
	}
}

// A paste that does not end must not take all of the memory.
func TestHugePaste(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	pieces := []string{"a", "é", "世界", "👍", "\r\n", "\r", "\n", "\x1b[201", "\x1b["}
	var in strings.Builder
	for in.Len() < 3*mostPaste {
		in.WriteString(strings.Repeat(pieces[r.Intn(len(pieces))], 1+r.Intn(500)))
	}
	all := in.String() + "."
	d := &decoder{}
	d.feed([]byte("\x1b[200~"))
	got, parts := "", 0
	for rest := all + pasteEnd + "q"; ; {
		if ev, ok := d.next(false); ok {
			if ev.Kind != EventPaste {
				if ev.Key != 'q' || rest != "" {
					t.Fatal(ev)
				}
				break
			}
			if !utf8.ValidString(ev.Text) {
				t.Fatal("a character is split")
			}
			got += ev.Text
			parts++
			continue
		}
		if len(d.buf)-d.off > mostPaste+1<<17 {
			t.Fatal(len(d.buf), "bytes are kept")
		}
		n := min(len(rest), 1<<16-r.Intn(9))
		d.feed([]byte(rest[:n]))
		rest = rest[n:]
	}
	if want := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(all); got != want || parts < 3 {
		t.Errorf("%d bytes in %d parts, not the same as %d", len(got), parts, len(want))
	}
}

// Whoever is at the other end can claim any size of the window.
func TestHugeWindow(t *testing.T) {
	p := newPTY(t)
	p.resize(65535, 65535)
	term := p.open(Options{Mouse: true})
	defer term.Close()
	if term.W != 65535 || term.H < 1 || term.W*term.H > 1<<20 {
		t.Errorf("%d by %d", term.W, term.H)
	}
	p.typed("\x1b[<0;16777215;16777215M")
	if ev, ok := term.Poll(5 * time.Second); !ok || ev.X != term.W-1 || ev.Y != term.H-1 {
		t.Errorf("%+v", ev)
	}
}

func TestForeignReplies(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b]lrm -rf\x1b\\q": "q", "\x1b]Licon\x07q": "q", "\x1b_Gi=1;OK\x1b\\q": "q", "\x1b[24;3Rq": "q",
		"\x1b[1;3R": "alt+f3", "\x1b]q": "alt+] q", "\x1b_q": "alt+_ q", "\x1b_1": "alt+_ 1", "\x1b]": "alt+]", "\x1b_": "alt+_",
	} {
		d := &decoder{}
		d.feed([]byte(in))
		if got := strings.Join(strings.Fields(decode(d, true)), " "); got != want {
			t.Errorf("%q: got %s, want %s", in, got, want)
		}
	}
}

func TestFilePickerNames(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"-rf", "a.pdf", "a\u200b.pdf", "b.pdf" + strings.Repeat(" ", 60) + ".sh"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Skip(err)
		}
	}
	old, _ := os.Getwd()
	defer os.Chdir(old)
	os.Chdir(dir)
	var f FilePicker
	s := NewScreen(20, 6)
	f.Draw(s.View())
	rows := strings.Split(s.String(), "\n")
	if rows[2] == rows[3] || !strings.HasSuffix(rows[4], "…") {
		t.Errorf("%q", rows)
	}
	f.Handle(Event{Kind: EventKey, Key: KeyEnter})
	if f.Picked != "./-rf" {
		t.Errorf("picked %q", f.Picked)
	}
}

// A text must not affect what is drawn next to it.
func TestNeighbours(t *testing.T) {
	newMark := "\u1ad0"
	if RuneWidth(0x1ad0) == 1 {
		newMark = "\U0001171e" // the other is not a mark for this version of Go
	}
	for _, tt := range []struct{ text, want, no string }{
		{"é\u200d│", "é", "\u200d"},                                                // tmux would add the line to the first cell
		{"│🇩🇪", "\x1b[2H   \x1b[2;2H🇩🇪\x1b[2H│", "│🇩"},                             // or the flag to the line
		{"☝🏽🇩🇪", "🇩🇪\x1b[2H\x1b[2X☝\x1b[2;5H", "🇩🇪\x1b[2H\x1b[2X☝🏽"},               // which must not become wide later
		{"🇩│", "\ufffd", "🇩"},                                                      // or half a flag to anything
		{"🏽👍", "\ufffd", "🏽"},                                                      // likewise
		{"a\u3164\uffa0b", "ab", "\u3164"},                                         // these take no space on some terminals
		{"         ㉈\u0301", "\x1b[X㉈", "\u0301"},                                  // may be too wide for the last column
		{"         x" + newMark, "\x1b[Xx", newMark},                               // so may this
		{"         x\u0301", "\x1b[?7hx\u0301\x1b[?7l", "\x1b[?7hx\u0301\x1b[?7h"}, // but not this
	} {
		s := NewScreen(10, 3)
		s.Render(nil)
		s.View().Print(0, 1, Style{}, tt.text)
		if got := string(s.Render(nil)); !strings.Contains(got, tt.want) || strings.Contains(got, tt.no) {
			t.Errorf("%+q: %q, want %q in it", tt.text, got, tt.want)
		}
		if got := string(s.Render(nil)); strings.Contains(got, "\x1b[X") {
			t.Errorf("%+q: %q is drawn again", tt.text, got)
		}
	}
}

func TestReveal(t *testing.T) {
	for _, name := range []string{"a.go", "日本", "e\u0301", "👩\u200d🚀", "❤\ufe0f", "می\u200cخواهم", "\u1112\u1161\u11ab", "🏴\U000e0067\U000e007f"} {
		if got := reveal(name); got != name {
			t.Errorf("%+q becomes %+q", name, got)
		}
	}
	for name, want := range map[string]string{"\u0301az": "�az", "a\u200dz": "a�z", "a\U000e0041z": "a�z", "a\ufe0f": "a�", "漢\U000e0100": "漢�",
		"a\u200b": "a�", "a\u034f": "a�", "日\u200d": "日�"} {
		if got := reveal(name); got != want {
			t.Errorf("%+q becomes %+q, want %+q", name, got, want)
		}
	}
}

// If the terminal is given back twice, the second time must not wipe the screen of
// the shell.
func TestAbandonTwice(t *testing.T) {
	p := newPTY(t)
	term := p.open(Options{})
	term.leave()
	p.expect(leaveSeq)
	term.mu.Lock()
	term.abandon()
	term.mu.Unlock()
	p.expect("\x1b[0 q" + mouseOff + restoreSeq)
	term.raw = true // so that Close has something to do
	term.Close()
	if s := (Key(1<<31) | KeyF1).String(); !strings.HasSuffix(s, "unknown") {
		t.Error(s)
	}
}
