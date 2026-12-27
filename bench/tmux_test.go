package bench

import (
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	ktui "github.com/BackendStack21/kTerminalUI"
)

// TestAgainstTmux plays random frames to a real terminal emulator that shares no
// code with us and compares what it shows.
func TestAgainstTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	const w, h = 60, 12
	dir := t.TempDir()
	fifo, sock := filepath.Join(dir, "fifo"), filepath.Join(dir, "sock")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	tmux := func(args ...string) string {
		out, err := exec.Command("tmux", append([]string{"-S", sock, "-f", "/dev/null", "-u"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	tmux("new-session", "-d", "-x", strconv.Itoa(w), "-y", strconv.Itoa(h), "stty raw -echo; cat "+fifo)
	defer exec.Command("tmux", "-S", sock, "kill-server").Run()
	tmux("set", "-g", "status", "off")
	tmux("resize-window", "-x", strconv.Itoa(w), "-y", strconv.Itoa(h))
	out, err := os.OpenFile(fifo, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	out.WriteString("\x1b[?1049h\x1b[?7l")

	texts := []string{
		"hello world", "a  b", "世界你好", "e\u0301a\u0308", "한국어", "─┼═", "ｶﾀｶﾅ", "👍", "🚀 go", "   ",
		"\x1b[2J\x1b[31mhostile", "\u009b2J", "a\nb\tc", "x\u202ey\u200bz", "\xff\xfe", "\x1b]0;title\x07", "\x0e\x0f\x05",
		"☱x☲", "☱☱", // wide since Unicode 16, but not for this tmux
	}
	trigrams := strings.NewReplacer("☱", "☱ ", "☲", "☲ ")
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
		want := strings.Split(trigrams.Replace(s.String()), "\n")
		for i := range want {
			want[i] = strings.TrimRight(want[i], " ")
		}
		var got string
		for try := 0; ; try++ {
			lines := strings.Split(tmux("capture-pane", "-p"), "\n")
			for i := range lines {
				lines[i] = strings.TrimRight(lines[i], " ")
			}
			got = strings.Join(lines, "\n")
			pos := tmux("display", "-p", "#{cursor_x},#{cursor_y}")
			if got == strings.Join(want, "\n") && strings.TrimSpace(pos) == strconv.Itoa(cx)+","+strconv.Itoa(cy) {
				break
			}
			if try == 50 {
				g, w := strings.Split(got, "\n"), want
				for y := 0; y < h; y++ {
					if g[y] != w[y] {
						t.Errorf("row %d\n got %q\nwant %q", y, g[y], w[y])
					}
				}
				t.Fatalf("seed %d frame %d, cursor %s, want %d,%d", seed, frame, pos, cx, cy)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}
