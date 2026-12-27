package ktui

import (
	"fmt"
	"strings"
	"testing"
)

func decode(d *decoder, final bool) string {
	var out []string
	for {
		ev, ok := d.next(final)
		if !ok {
			return strings.Join(out, " ")
		}
		switch ev.Kind {
		case EventPaste:
			out = append(out, fmt.Sprintf("paste(%q)", ev.Text))
		case EventMouse:
			out = append(out, fmt.Sprintf("%v@%d,%d", ev.Key, ev.X, ev.Y))
		default:
			out = append(out, ev.Key.String())
		}
	}
}

var inputs = []struct{ in, want string }{
	{"aZ 世", "a Z space 世"},
	{"\r\t\x7f\x08\x00", "enter tab backspace backspace ctrl+space"},
	{"\x03\x1a\x1f", "ctrl+c ctrl+z ctrl+_"},
	{"\x1b", "esc"},
	{"\x1b\x1b", "esc esc"},
	{"\x1ba\x1bé\x1b\r", "alt+a alt+é alt+enter"},
	{"\x1b[", "alt+["},
	{"\x1bO", "alt+O"},
	{"\x1b[A\x1b[B\x1b[C\x1b[D\x1b[H\x1b[F", "up down right left home end"},
	{"\x1bOA\x1bOP\x1bOS\x1bOM\x1bOp", "up f1 f4 enter 0"},
	{"\x1b[1~\x1b[2~\x1b[3~\x1b[4~\x1b[5~\x1b[6~", "home insert delete end pgup pgdn"},
	{"\x1b[11~\x1b[15~\x1b[17~\x1b[21~\x1b[23~\x1b[24~", "f1 f5 f6 f10 f11 f12"},
	{"\x1b[[A\x1b[[E", "f1 f5"},
	{"\x1b[1;5C\x1b[3;2~\x1b[1;7A\x1b[Z", "ctrl+right shift+delete ctrl+alt+up shift+tab"},
	{"\x1b[27u\x1b[99;5u\x1b[13;2u\x1b[97;69u", "esc ctrl+c shift+enter ctrl+a"},
	{"\x1b[97:65;2u\x1b[97;9u\x1b[57399u\x1b[57358u", "A 0"},
	{"\x1bOa\x1bOd\x1bO2P\x1bO5Cx\x1bOE", "ctrl+up ctrl+left shift+f1 ctrl+right x"},
	{"\x1b[3$x\x1b[7^\x1b[8@\x1b[a\x1b[c", "shift+delete x ctrl+home ctrl+shift+end shift+up shift+right"},
	{"\x1b\x1b[A\x1b\x1bOB\x1b\x1b[3~\x1b\x1bx", "alt+up alt+down alt+delete esc alt+x"},
	{"\x1b]11;rgb:0000/0000/0000\x1b\\a\x1b]4;1;x\ab\x1bP1$r0m\x1b\\c\x1bP>|term\x1b\\d\x1b]10;x\x1b[A", "a b c d up"},
	{"\x1b]x\x1bPy", "alt+] x alt+P y"},
	{"\x1b[32;2u\x1b[27;2;33~\x1b[33;2u\x1b[70;2u", "space ! ! F"},
	{"\x1bA\x1b[97;4u\x1b[97:65;4u\x1b[97:65;6u", "alt+A alt+A alt+A ctrl+shift+a"},
	{"\x1b<\x1b[44:60;4u\x1b[233:201;4u\x1b[9;2u", "alt+< alt+< alt+É shift+tab"},
	{"\x1b[1089::99;5u\x1b[1089:1057:99;6u\x1b[1089::99;3u", "ctrl+c ctrl+shift+c alt+с"}, // on a Cyrillic layout
	{"\x1b[27;5;13~", "ctrl+enter"},
	{"\x1b[<0;5;3M\x1b[<0;5;3m\x1b[<32;6;3M\x1b[<35;6;3M", "mouse-left@4,2 mouse-release@4,2 mouse-drag@5,2"},
	{"\x1b[<64;1;1M\x1b[<81;1;1M\x1b[<2;300;200M", "wheel-up@0,0 ctrl+wheel-down@0,0 mouse-right@299,199"},
	{"\x1b[200~a\r\nb\x1b[A\rc\x1b[201~d", `paste("a\nb\x1b[A\nc") d`},
	{"\x1b[?1;2c\x1b[999~\x1b[1;1x", ""},
	{"\x1b[12\x1b[A", "up"},
	{"\x1b[99999999999999999999A\x1b[;;;;;;;;A", "up up"},
	{"\xff\xe4\xb8", "\uFFFD \uFFFD \uFFFD"},
}

func TestInput(t *testing.T) {
	for _, tc := range inputs {
		d := &decoder{}
		d.feed([]byte(tc.in))
		if got := strings.TrimSpace(decode(d, false) + " " + decode(d, true)); got != tc.want {
			t.Errorf("%q: got %s, want %s", tc.in, got, tc.want)
		}
		if d.partial() {
			t.Errorf("%q: input left over", tc.in)
		}

		// The same must come out however reads split the stream.
		d = &decoder{}
		var got []string
		for i := range []byte(tc.in) {
			d.feed([]byte{tc.in[i]})
			if s := decode(d, i == len(tc.in)-1); s != "" {
				got = append(got, s)
			}
		}
		if s := strings.Join(got, " "); s != tc.want {
			t.Errorf("%q byte by byte: got %s, want %s", tc.in, s, tc.want)
		}
	}
}

func TestBuffer(t *testing.T) {
	var d decoder
	d.feed([]byte("\xc3"))
	for i := 0; i < 1000; i++ {
		d.feed([]byte(strings.Repeat("\xa9\xc3", 2000)))
		if n := strings.Count(decode(&d, false), "é"); n != 2000 {
			t.Fatal("got", n)
		}
	}
	if cap(d.buf) > 1<<16 {
		t.Error("holds", cap(d.buf), "bytes that are done")
	}
	d = decoder{}
	d.feed([]byte("\x1b]52;"))
	for i := 0; i < 1000; i++ {
		d.feed([]byte(strings.Repeat("a", 4096)))
		decode(&d, false)
	}
	if cap(d.buf) > 1<<18 {
		t.Error("holds", cap(d.buf), "bytes of a reply without an end")
	}
}

func TestLongPaste(t *testing.T) {
	d := &decoder{}
	d.feed([]byte("\x1b[200~"))
	chunk := []byte(strings.Repeat("x", 4096))
	for i := 0; i < 2000; i++ { // hangs if the end is searched from the start
		d.feed(chunk)
		if s := decode(d, false); s != "" {
			t.Fatal(s)
		}
	}
	d.feed([]byte(pasteEnd))
	if ev, ok := d.next(false); !ok || len(ev.Text) != 2000*4096 {
		t.Fatal("paste lost")
	}
}
