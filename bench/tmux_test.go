package bench

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	ktui "github.com/BackendStack21/kTerminalUI"
)

// startTmux returns a function that runs commands of tmux, and what to write to in
// order to have it on its screen.
func startTmux(t *testing.T, w, h int) (tmux func(args ...string) string, out *os.File) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	dir := t.TempDir()
	fifo, sock := filepath.Join(dir, "fifo"), filepath.Join(dir, "sock")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	tmux = func(args ...string) string {
		out, err := exec.Command("tmux", append([]string{"-S", sock, "-f", "/dev/null", "-u"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	tmux("new-session", "-d", "-x", strconv.Itoa(w), "-y", strconv.Itoa(h), "stty raw -echo; cat "+fifo)
	t.Cleanup(func() { exec.Command("tmux", "-S", sock, "kill-server").Run() })
	tmux("set", "-g", "status", "off")
	tmux("resize-window", "-x", strconv.Itoa(w), "-y", strconv.Itoa(h))
	out, err := os.OpenFile(fifo, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { out.Close() })
	out.WriteString("\x1b[?1049h\x1b[?7l")
	return tmux, out
}

// A text may be full of marks that the terminal does not know. That must not change
// anything but the cells of that text.
func TestHostileMarks(t *testing.T) {
	const w, h = 30, 6
	tmux, out := startTmux(t, w, h)
	s := ktui.NewScreen(w, h)
	n := 0
	for r := rune(0x300); r < 0x1e950; r++ {
		if ktui.RuneWidth(r) != 0 || !unicode.In(r, unicode.Mn, unicode.Me) && r < 0x30000 && !unicode.Is(unicode.Hangul, r) {
			continue
		}
		mark := strings.Repeat(string(r), 64/len(string(r)))
		if n++; n%h != 0 { // several at once, for speed
			s.View().Print(4, n%h-1, ktui.Style{}, "x"+mark)
			s.View().Print(w-1, n%h-1, ktui.Style{}, "x"+mark)
			continue
		}
		s.View().Print(w-1, h-1, ktui.Style{}, "x"+mark)
		for y := 0; y < h; y++ {
			s.View().Print(0, y, ktui.Style{}, strconv.Itoa(n%7*100+y))
			s.View().Print(5, y, ktui.Style{}, "trusted")
		}
		out.Write(s.Render(nil))
		for try := 0; ; try++ {
			got, bad := strings.Split(tmux("capture-pane", "-p"), "\n"), ""
			for y := 0; y < h; y++ {
				if !strings.HasPrefix(got[y], strconv.Itoa(n%7*100+y)) || !strings.Contains(got[y], "trusted") {
					bad += got[y] + "\n"
				}
			}
			if bad == "" {
				break
			}
			if try == 50 {
				t.Fatalf("up to %U:\n%s", r, bad)
			}
			time.Sleep(2 * time.Millisecond)
		}
		s.Clear()
	}
	t.Log(n, "marks")
}

// Trusted and hostile texts take turns in each row. Whatever the hostile ones are, the
// others have to be where they belong, and so has the cursor.
func TestHostileText(t *testing.T) {
	const w, h = 60, 12
	tmux, out := startTmux(t, w, h)
	seed := time.Now().UnixNano()
	if s, err := strconv.ParseInt(os.Getenv("SEED"), 10, 64); err == nil {
		seed = s
	}
	r := rand.New(rand.NewSource(seed))
	planes := []int{0x900, 0x3400, 0x10000, 0x20000, 0xe0200}
	char := func() string {
		for {
			if c := rune(r.Intn(planes[r.Intn(len(planes))])); c >= 0xa0 && utf8.ValidRune(c) {
				return string(c)
			}
		}
	}
	nasty := []string{"🇩🇪", "🇩", "🏽", "\u3164", "\u200d", "👩\u200d", "ᄀ", "ᅡ", "\ufe0f", "\u0301", "㉈", "\U0001171e", "☝" + strings.Repeat("\u0733", 12), "é" + strings.Repeat("\u0301", 12) + "\u200d👍", "👨\u200d👩\u200d👧\u200d👦", "👍", "~", "漢", "☝", "\u00ad", "\u200c", "\u115f", "\uffa0"}
	hostile := func() (s string) {
		for n := 1 + r.Intn(4); n > 0; n-- {
			if c := char(); r.Intn(2) == 0 {
				s += strings.Repeat(c, 1+r.Intn(3)*r.Intn(12))
			} else {
				s += nasty[r.Intn(len(nasty))]
			}
		}
		return s
	}
	type part struct {
		text string // "" if it is hostile
		evil string
		w    int
	}
	row := func() (row []part) {
		for x, good := 0, r.Intn(2) == 0; x < w; good = !good {
			p := part{w: 1 + r.Intn(4)}
			if w-x-p.w < 2 {
				p.w = w - x
			}
			if x += p.w; good {
				for i := 0; i < p.w; i++ {
					p.text += string(rune('A' + r.Intn(26)))
				}
				if p.w == 3 {
					p.text = []string{"│AB", "AB│", "界C", "D각", "E…│", p.text}[r.Intn(6)]
				}
			} else if r.Intn(8) > 0 {
				p.evil = hostile()
			}
			row = append(row, p)
		}
		return row
	}
	s := ktui.NewScreen(w, h)
	rows := make([][]part, h)
	for frame := 0; frame < 250; frame++ {
		if n := r.Intn(9); n < 3 { // move up
			copy(rows, rows[n:])
			for y := h - n; y < h; y++ {
				rows[y] = row()
			}
		}
		s.Clear()
		want := make([]*regexp.Regexp, h)
		shown := strings.Split(tmux("capture-pane", "-p"), "\n")
		for y := range rows {
			if rows[y] == nil || r.Intn(3) == 0 {
				rows[y] = row()
			}
			x, exp := 0, "^"
			for i, p := range rows[y] {
				v := s.View().Sub(x, y, p.w, 1).Paint(ktui.Style{Bg: ktui.Color(i%5/4) * ktui.Red})
				if v.Print(0, 0, ktui.Style{}, p.text+p.evil); p.text != "" {
					exp += p.text
				} else {
					exp += "[^A-Z]*?"
				}
				x += p.w
			}
			want[y] = regexp.MustCompile(exp + "[^A-Z]*$")
		}
		cx, cy := r.Intn(w), r.Intn(h)
		s.View().Cursor(cx, cy)
		out.Write(s.Render(nil))
		for try := 0; ; try++ {
			got := strings.Split(tmux("capture-pane", "-p", ";", "display", "-p", "#{cursor_x},#{cursor_y}"), "\n")
			bad := ""
			for y := range rows {
				if !want[y].MatchString(got[y]) {
					bad += fmt.Sprintf("row %d %+q\n got %+q\nbefore %+q\n", y, fmt.Sprint(rows[y]), got[y], shown[y])
				}
			}
			if pos := fmt.Sprintf("%d,%d", cx, cy); bad == "" && got[h] == pos {
				break
			}
			if try == 50 {
				t.Fatalf("seed %d frame %d, cursor %s, want %d,%d\n%s", seed, frame, got[h], cx, cy, bad)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
}

// TestAgainstTmux plays random frames to a real terminal emulator that shares no
// code with us and compares what it shows.
func TestAgainstTmux(t *testing.T) {
	const w, h = 60, 12
	tmux, out := startTmux(t, w, h)

	texts := []string{
		"hello world", "a  b", "世界你好", "e\u0301a\u0308", "한국어", "─┼═", "ｶﾀｶﾅ", "👍", "🚀 go", "   ",
		"\x1b[2J\x1b[31mhostile", "\u009b2J", "a\nb\tc", "x\u202ey\u200bz", "\xff\xfe", "\x1b]0;title\x07", "\x0e\x0f\x05",
		"☰x☲", "☰☰", "䷀", "❤️CDEF", "⚠️  disk", "🇩🇪🇫🇷", "👍🏽!", "👩‍💻 x", "ab\u061ccd", "\u180e", "\U000e0001",
		"ｶﾞ", "㇤x", "؀٢٠", "a\u0903b",
	}
	// Find characters that are wide, but not for this version of tmux.
	var pairs []string
	for i, c := range []string{"☰", "☲", "䷀", "❤️", "⚠️", "㇤"} {
		row := "\x1b[" + strconv.Itoa(i+1) + "H"
		out.WriteString(row + c + row[:len(row)-1] + ";3HX")
		show := ""
		for try := 0; !strings.HasSuffix(show, "X") && try < 200; try++ {
			time.Sleep(5 * time.Millisecond)
			show = strings.Split(tmux("capture-pane", "-p"), "\n")[i]
		}
		if show == c+" X" {
			pairs = append(pairs, c, c+" ")
		}
	}
	t.Logf("narrow: %q", pairs)
	narrow := strings.NewReplacer(pairs...)
	seed := time.Now().UnixNano()
	r := rand.New(rand.NewSource(seed))
	s := ktui.NewScreen(w, h)
	for frame := 0; frame < 150; frame++ {
		if r.Intn(3) == 0 {
			s.Clear()
		}
		if r.Intn(2) == 0 { // a log that moves up and down
			log := s.View().Sub(0, r.Intn(3), w, h-r.Intn(5)).Paint(ktui.Style{})
			for top, y := r.Intn(6), 0; y < log.H; y++ {
				log.Print((top+y)%5, y, ktui.Style{Bg: ktui.Color(r.Intn(9)/8) * ktui.Red}, "line "+strconv.Itoa(top+y)+texts[(top+y)%len(texts)])
			}
		}
		for n := r.Intn(15); n > 0; n-- {
			v := s.View().Sub(r.Intn(w), r.Intn(h), r.Intn(w), r.Intn(h))
			st := ktui.Style{Fg: ktui.Color(r.Intn(2)) * ktui.Red, Attr: ktui.Attr(r.Intn(128))}
			switch r.Intn(5) {
			case 0:
				v = v.Paint(st)
			case 1:
				v = v.Box(ktui.Rounded, st, texts[r.Intn(len(texts))])
			}
			v.Print(r.Intn(w)-5, r.Intn(h), st, texts[r.Intn(len(texts))])
		}
		cx, cy := r.Intn(w), r.Intn(h)
		s.View().Cursor(cx, cy)
		if _, err := out.Write(s.Render(nil)); err != nil {
			t.Fatal(err)
		}
		want := strings.Split(narrow.Replace(s.String()), "\n")
		for try := 0; ; try++ {
			got := strings.Split(tmux("capture-pane", "-p"), "\n")
			pos := strings.TrimSpace(tmux("display", "-p", "#{cursor_x},#{cursor_y}"))
			bad := -1
			for y := 0; y < h && bad < 0; y++ {
				if !same(got[y], want[y]) {
					bad = y
				}
			}
			if bad < 0 && pos == strconv.Itoa(cx)+","+strconv.Itoa(cy) {
				break
			}
			if try == 50 {
				if bad >= 0 {
					t.Errorf("row %d\n got %q\nwant %q", bad, got[bad], want[bad])
				}
				t.Fatalf("seed %d frame %d, cursor %s, want %d,%d", seed, frame, pos, cx, cy)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// same compares two rows, apart from trailing blanks. What tmux makes of
// flags, skin tones and joined emoji varies, so in rows with any of these only the
// rest is compared.
func same(got, want string) bool {
	if strings.ContainsAny(want, "🇩🇪🇫🇷🏽\u200d") {
		got, want = strings.Map(plain, got), strings.Map(plain, want)
	}
	return strings.TrimRight(got, " ") == strings.TrimRight(want, " ")
}

func plain(r rune) rune {
	if r == ' ' || r == 0x200d || r >= 0x1f000 {
		return -1
	}
	return r
}
