package ktui

import (
	"fmt"
	"testing"
)

// An encoder written from the description of the kitty keyboard protocol, for the
// progressive enhancements 1 and 4, by someone who had not seen the decoder.
type kkey struct{ key, shifted, base rune }

func kittyText(k kkey, mods int, locks int) string { // mods: 1 shift 2 alt 4 ctrl
	if mods&^1 == 0 {
		r := k.key
		if mods&1 != 0 && k.shifted != 0 {
			r = k.shifted
		}
		return string(r)
	}
	s := fmt.Sprintf("\x1b[%d", k.key)
	sh := mods&1 != 0 && k.shifted != 0 && k.shifted != k.key
	if sh {
		s += fmt.Sprintf(":%d", k.shifted)
	}
	if k.base != 0 && k.base != k.key {
		if !sh {
			s += ":"
		}
		s += fmt.Sprintf(":%d", k.base)
	}
	return s + fmt.Sprintf(";%du", 1+mods+locks)
}

func TestKittyEncoder(t *testing.T) {
	row := func(us, uns, sh string) (out []kkey) {
		u, a, b := []rune(us), []rune(uns), []rune(sh)
		for i := range u {
			out = append(out, kkey{a[i], b[i], u[i]})
		}
		return
	}
	const us = "`1234567890-=qwertyuiop[]\\asdfghjkl;'zxcvbnm,./ "
	layouts := map[string][]kkey{
		"us": row(us, us, "~!@#$%^&*()_+QWERTYUIOP{}|ASDFGHJKL:\"ZXCVBNM<>? "),
		"ru": row(us, "ё1234567890-=йцукенгшщзхъ\\фывапролджэячсмитьбю. ", "Ё!\"№;%:?*()_+ЙЦУКЕНГШЩЗХЪ/ФЫВАПРОЛДЖЭЯЧСМИТЬБЮ, "),
		"de": row(us, "^1234567890ß´qwertzuiopü+#asdfghjklöäyxcvbnm,.- ", "°!\"§$%&/()=?`QWERTZUIOPÜ*'ASDFGHJKLÖÄYXCVBNM;:_ "),
		"fr": row(us, "²&é\"'(-è_çà)=azertyuiop^$*qsdfghjklmùwxcvbn,;:! ", "~1234567890°+AZERTYUIOP¨£µQSDFGHJKLM%WXCVBN?./§ "),
		"dv": row(us, "`1234567890[]',.pyfgcrl/=\\aoeuidhtns-;qjkxbmwvz ", "~!@#$%^&*(){}\"<>PYFGCRL?+|AOEUIDHTNS_:QJKXBMWVZ "),
	}
	check := func(what, in, want string) {
		d := decoder{}
		d.feed([]byte(in))
		ev, ok := d.next(false)
		got := ev.Key.String()
		if !ok {
			got = "NONE"
		}
		if _, more := d.next(true); more {
			got += "+more"
		}
		if got != want {
			t.Errorf("%s %q: got %s want %s", what, in, got, want)
		}
		d, got = decoder{}, ""
		for i := range []byte(in) {
			d.feed([]byte{in[i]})
			if ev, ok := d.next(false); ok {
				got += ev.Key.String()
			}
		}
		if ev, ok := d.next(true); ok {
			got += ev.Key.String()
		}
		if got != want && want != "NONE" {
			t.Errorf("split %s %q: got %s want %s", what, in, got, want)
		}
	}
	pre := func(m int) (s string) {
		if m&4 != 0 {
			s += "ctrl+"
		}
		if m&2 != 0 {
			s += "alt+"
		}
		if m&1 != 0 {
			s += "shift+"
		}
		return
	}
	name := func(r rune) string {
		if r == ' ' {
			return "space"
		}
		return string(r)
	}
	for l, keys := range layouts {
		for _, k := range keys {
			for m := 0; m < 8; m++ {
				for _, lock := range []int{0, 64, 128, 192} {
					want := ""
					switch {
					case m&4 != 0: // key named without shift; base layout for non-ASCII
						r := k.key
						if r >= 0x80 && k.base != ' ' {
							r = k.base
						}
						want = pre(m) + name(r)
					case m&1 != 0:
						want = pre(m&^1) + name(k.shifted)
					default:
						want = pre(m) + name(k.key)
					}
					check(l, kittyText(k, m, lock), want)
				}
			}
		}
	}
	// functional keys
	fn := []struct {
		num  int
		fin  byte
		name string
	}{{27, 'u', "esc"}, {13, 'u', "enter"}, {9, 'u', "tab"}, {127, 'u', "backspace"}, {2, '~', "insert"}, {3, '~', "delete"},
		{1, 'D', "left"}, {1, 'C', "right"}, {1, 'A', "up"}, {1, 'B', "down"}, {5, '~', "pgup"}, {6, '~', "pgdn"}, {1, 'H', "home"}, {1, 'F', "end"},
		{7, '~', "home"}, {8, '~', "end"}, {1, 'P', "f1"}, {11, '~', "f1"}, {1, 'Q', "f2"}, {12, '~', "f2"}, {13, '~', "f3"}, {1, 'S', "f4"}, {14, '~', "f4"},
		{15, '~', "f5"}, {17, '~', "f6"}, {18, '~', "f7"}, {19, '~', "f8"}, {20, '~', "f9"}, {21, '~', "f10"}, {23, '~', "f11"}, {24, '~', "f12"},
		{57414, 'u', "enter"}, {57417, 'u', "left"}, {57418, 'u', "right"}, {57419, 'u', "up"}, {57420, 'u', "down"}, {57421, 'u', "pgup"}, {57422, 'u', "pgdn"},
		{57423, 'u', "home"}, {57424, 'u', "end"}, {57425, 'u', "insert"}, {57426, 'u', "delete"}}
	for m := 0; m < 64; m++ {
		for _, lock := range []int{0, 64, 128, 192} {
			for _, k := range fn {
				in := ""
				if m+lock == 0 {
					if k.fin == 'u' || k.fin == '~' {
						in = fmt.Sprintf("\x1b[%d%c", k.num, k.fin)
					} else {
						in = fmt.Sprintf("\x1b[%c", k.fin)
					}
				} else {
					in = fmt.Sprintf("\x1b[%d;%d%c", k.num, 1+m+lock, k.fin)
				}
				want := pre(m&7) + k.name
				if m&0x38 != 0 {
					want = "NONE"
				}
				check("fn", in, want)
			}
		}
	}
	for i, c := range "0123456789./*-+" {
		check("kp", fmt.Sprintf("\x1b[%du", 57399+i), string(c))
		check("kp", fmt.Sprintf("\x1b[%d;129u", 57399+i), string(c))
		check("kp", fmt.Sprintf("\x1b[%d;133u", 57399+i), "ctrl+"+string(c))
	}
	for c := 57344; c < 57455; c++ { // everything else must be silent
		if c >= 57399 && c <= 57426 {
			continue
		}
		check("other", fmt.Sprintf("\x1b[%du", c), "NONE")
		check("other", fmt.Sprintf("\x1b[%d;5u", c), "NONE")
	}
	check("kpbegin", "\x1b[E", "NONE")
	check("kpbegin", "\x1b[57427~", "NONE")
}
