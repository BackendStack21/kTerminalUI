package ktui

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Key identifies a key or mouse action together with the modifiers held. For
// characters it is the character itself, so keys are compared like this:
//
//	switch ev.Key {
//	case 'q', ktui.Ctrl | 'c':
//	case ktui.KeyUp, ktui.WheelUp:
//	case ktui.Shift | ktui.KeyTab:
//	}
//
// Shift is only reported where the character does not already tell: Shift+a is
// 'A'. With Ctrl, letters are lower case.
type Key uint32

// Modifiers, to be combined with a key.
const (
	Shift Key = 1 << (24 + iota)
	Alt
	Ctrl

	mods = Shift | Alt | Ctrl
)

const (
	KeyEsc Key = utf8.MaxRune + 1 + iota
	KeyEnter
	KeyTab
	KeyBackspace
	KeyInsert
	KeyDelete
	KeyHome
	KeyEnd
	KeyPgUp
	KeyPgDn
	KeyUp
	KeyDown
	KeyRight
	KeyLeft
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12

	// Mouse actions, only reported with Options.Mouse.
	MouseLeft
	MouseMiddle
	MouseRight
	MouseRelease
	MouseDrag
	WheelUp
	WheelDown
	WheelLeft
	WheelRight
)

var keyNames = strings.Fields("esc enter tab backspace insert delete home end pgup pgdn " +
	"up down right left f1 f2 f3 f4 f5 f6 f7 f8 f9 f10 f11 f12 " +
	"mouse-left mouse-middle mouse-right mouse-release mouse-drag " +
	"wheel-up wheel-down wheel-left wheel-right")

// Rune returns the character k types into a text field, or 0 if it is not a
// plain character.
func (k Key) Rune() rune {
	if k < ' ' || k >= KeyEsc {
		return 0
	}
	return rune(k)
}

// String returns a readable name such as "ctrl+c", "shift+tab" or "q".
func (k Key) String() string {
	s := ""
	if k&Ctrl != 0 {
		s += "ctrl+"
	}
	if k&Alt != 0 {
		s += "alt+"
	}
	if k&Shift != 0 {
		s += "shift+"
	}
	switch k &^= mods; {
	case k == ' ':
		return s + "space"
	case k < KeyEsc:
		return s + string(rune(k))
	}
	if i := k - KeyEsc; i < Key(len(keyNames)) {
		return s + keyNames[i]
	}
	return s + "unknown"
}

// EventKind tells what an [Event] is about.
type EventKind uint8

const (
	EventKey    EventKind = iota + 1 // Key was pressed
	EventMouse                       // Key says what the mouse did at X, Y
	EventPaste                       // Text was pasted, maybe not all of it: more than 16 MB come in parts
	EventResize                      // the terminal is now X by Y
	EventTick                        // Options.Tick elapsed
	EventUser                        // Data was passed to Term.Post
	EventQuit                        // the terminal closed or a signal asks to terminate
)

// Event is something that happened. Key is zero unless Kind is EventKey or
// EventMouse, so programs can usually switch on Key without looking at Kind.
type Event struct {
	Kind EventKind
	Key  Key
	X, Y int
	Text string
	Data any
}

// decoder turns the terminal's byte stream into events.
type decoder struct {
	buf     []byte // buf[off:] is input yet to be decoded
	off     int
	pasting bool
	doubt   bool // the end of the paste may have been lost
	scanned int  // how much of buf[off:] is known not to end the paste
}

const pasteEnd = "\x1b[201~"

// mostPaste is the size at which a paste is handed over in parts, because one that
// never ends must not take all of the memory.
const mostPaste = 1 << 24

func (d *decoder) feed(b []byte) {
	if d.off >= len(d.buf)-d.off {
		if cap(d.buf) > 1<<16 && len(d.buf)-d.off < 1<<12 {
			d.buf, d.off = bytes.Clone(d.buf[d.off:]), 0 // after a large paste
		}
		d.buf, d.off = d.buf[:copy(d.buf, d.buf[d.off:])], 0
	}
	d.buf = append(d.buf, b...)
}

// partial reports whether undecoded input is waiting for its continuation.
func (d *decoder) partial() bool { return d.doubt || !d.pasting && d.off < len(d.buf) }

// paste returns the paste that ends after n more bytes.
func (d *decoder) paste(n int) Event {
	text := string(d.buf[d.off : d.off+n])
	d.off += n
	d.pasting, d.doubt, d.scanned = false, false, 0
	// Terminals send the Enter key's CR for line breaks.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return Event{Kind: EventPaste, Text: strings.ReplaceAll(text, "\r", "\n")}
}

// next returns the next complete event. If final is set the input is not going
// to continue, which is what tells the Esc key from an escape sequence.
func (d *decoder) next(final bool) (Event, bool) {
	if d.pasting && final {
		return d.paste(len(d.buf) - d.off), true
	}
	for d.off < len(d.buf) {
		b := d.buf[d.off:]
		if d.pasting {
			i := bytes.Index(b[d.scanned:], []byte(pasteEnd))
			if i < 0 {
				d.scanned = max(0, len(b)-len(pasteEnd)+1)
				if n := d.scanned; n >= mostPaste {
					for i := 0; i < 3 && !utf8.RuneStart(b[n]); i++ {
						n--
					}
					if b[n-1] == '\r' { // LF may follow
						n--
					}
					doubt := d.doubt
					ev := d.paste(n)
					d.pasting, d.doubt = true, doubt
					return ev, true
				}
				return Event{}, false
			}
			ev := d.paste(d.scanned + i)
			d.off += len(pasteEnd)
			return ev, true
		}
		ev, n := parse(b, final)
		if n == 0 {
			if final { // a sequence that was cut short
				d.off = len(d.buf)
			}
			break
		}
		d.off += n
		if ev.Kind == EventPaste {
			d.pasting = true
			continue
		}
		if ev.Kind != 0 {
			return ev, true
		}
	}
	return Event{}, false
}

// parse decodes the event at the start of b, which must not be empty. It
// returns its length, or 0 if b ends in the middle of it. The event is zero if
// it is of no interest, and has kind EventPaste where a paste begins.
func parse(b []byte, final bool) (Event, int) {
	c := b[0]
	switch {
	case c == 0x1b:
		return parseEsc(b, final)
	case c == '\r':
		return press(KeyEnter), 1
	case c == '\t':
		return press(KeyTab), 1
	case c == 0x7f, c == 0x08:
		return press(KeyBackspace), 1
	case c == 0:
		return press(Ctrl | ' '), 1
	case c < 0x1b:
		return press(Ctrl | Key(c+'a'-1)), 1
	case c < 0x20:
		return press(Ctrl | Key(c+'@')), 1
	case c < utf8.RuneSelf:
		return press(Key(c)), 1
	case !final && !utf8.FullRune(b):
		return Event{}, 0
	}
	r, n := utf8.DecodeRune(b)
	if r >= 0x80 && r < 0xa0 {
		return Event{}, n
	}
	return press(Key(r)), n
}

func press(k Key) Event { return Event{Kind: EventKey, Key: k} }

func parseEsc(b []byte, final bool) (Event, int) {
	if len(b) == 1 {
		if final {
			return press(KeyEsc), 1
		}
		return Event{}, 0
	}
	switch b[1] {
	case 0x1b:
		if len(b) == 2 && !final {
			return Event{}, 0
		}
		if len(b) == 2 || b[2] != '[' && b[2] != 'O' {
			return press(KeyEsc), 1
		}
		// Some terminals put another Esc before the sequence of a key for Alt.
		// If it is not one of these, it is a key press of its own.
		ev, n := parse(b[1:], final)
		if n == 0 && !final {
			return Event{}, 0
		}
		// Those with parameters for modifiers would say it there; those of rxvt have none.
		if ev.Kind != EventKey || ev.Key&Alt != 0 || ev.Key&mods != 0 && bytes.IndexByte(b[:n+1], ';') >= 0 {
			return press(KeyEsc), 1
		}
		ev.Key |= Alt
		return ev, n + 1
	case ']', 'P', '_':
		// Not Alt but a late reply to a program that ran before, if what
		// follows looks like it. It must not be taken for typing.
		if len(b) == 2 && !final {
			return Event{}, 0
		}
		if len(b) > 2 && (b[1] != '_' && b[2] >= '0' && b[2] <= '9' || b[1] == '_' && b[2] == 'G' ||
			b[1] == ']' && b[2]|0x20 == 'l' || b[1] == 'P' && strings.IndexByte(">!$+", b[2]) >= 0) {
			i := 2
			for ; i < len(b) && (b[i] >= ' ' || b[i] == 7 || b[i] == 0x1b); i++ {
				switch {
				case b[i] == 7:
					return Event{}, i + 1
				case b[i] == 0x1b && i+1 < len(b):
					if b[i+1] == '\\' {
						i += 2
					}
					return Event{}, i
				}
			}
			switch {
			case i < len(b): // there are no control characters in replies
			case i > 1<<16:
				return Event{}, i
			default:
				return Event{}, 0
			}
		}
	case '[':
		if len(b) > 2 || !final {
			return parseCSI(b)
		}
	case 'O':
		if len(b) > 2 {
			switch c := b[2]; {
			case c == 'M':
				return press(KeyEnter), 3
			case c >= 'j' && c <= 'y': // application keypad
				return press(Key(c - 0x40)), 3
			case c >= 'a' && c <= 'd': // rxvt
				return press(Ctrl | letterKey(c-'a'+'A')), 3
			case letterKey(c) != 0:
				return press(letterKey(c)), 3
			case c == 'E': // the middle of the keypad
				return Event{}, 3
			case c >= '2' && c <= '8': // modifiers, from old terminals
				if len(b) == 3 && !final {
					return Event{}, 0
				}
				if len(b) > 3 && letterKey(b[3]) != 0 {
					return csi([4]int{1, int(c - '0')}, [3]int{}, 0, b[3]), 4
				}
			}
		} else if !final {
			return Event{}, 0
		}
	}
	ev, n := parse(b[1:], final)
	if n == 0 {
		return Event{}, 0
	}
	ev.Key |= Alt
	return ev, n + 1
}

// letterKey maps the final byte of sequences like ESC [ A.
func letterKey(c byte) Key {
	switch {
	case c >= 'A' && c <= 'D':
		return KeyUp + Key(c-'A')
	case c == 'H':
		return KeyHome
	case c == 'F':
		return KeyEnd
	case c >= 'P' && c <= 'S':
		return KeyF1 + Key(c-'P')
	}
	return 0
}

func parseCSI(b []byte) (Event, int) {
	if len(b) > 2 && b[2] == '[' { // Linux console: ESC [ [ A is F1
		if len(b) == 3 {
			return Event{}, 0
		}
		if c := b[3]; c >= 'A' && c <= 'E' {
			return press(KeyF1 + Key(c-'A')), 4
		}
		return Event{}, 3
	}
	var p [4]int   // parameters
	var alt [3]int // the sub-parameters of the first one, separated by colons
	np, sub, private := 0, 0, byte(0)
	for i := 2; i < len(b); i++ {
		switch c := b[i]; {
		case c >= '0' && c <= '9':
			var v *int
			switch {
			case sub == 0 && np < len(p):
				v = &p[np]
			case np == 0 && sub < len(alt):
				v = &alt[sub]
			default:
				continue
			}
			*v = min(*v*10+int(c-'0'), 1<<24)
		case c == ';':
			np, sub = np+1, 0
		case c == ':':
			sub++
		case c >= '<' && c <= '?':
			private = c
		case c == '$' && private == 0 && p[0] > 0: // rxvt
			return csi(p, alt, private, c), i + 1
		case c >= 0x20 && c < 0x30: // intermediate bytes, unused by input
		case c >= 0x40 && c < 0x7f:
			return csi(p, alt, private, c), i + 1
		default: // not a control sequence after all
			return Event{}, i
		}
	}
	if len(b) > 256 {
		return Event{}, len(b)
	}
	return Event{}, 0
}

func csi(p [4]int, alt [3]int, private, final byte) Event {
	if private == '<' && (final == 'M' || final == 'm') {
		return mouse(p, final == 'm')
	}
	if private != 0 {
		return Event{} // a report nobody asked for
	}
	k := Key(0)
	switch final {
	case '~':
		switch {
		case p[0] == 200:
			return Event{Kind: EventPaste}
		case p[0] == 27: // xterm's modifyOtherKeys
			k = codeKey(p[2])
		case p[0] < len(tildeKeys):
			k = tildeKeys[p[0]]
		}
	case '$', '^', '@': // rxvt's way to say Shift, Ctrl or both
		if p[0] < len(tildeKeys) && tildeKeys[p[0]] != 0 {
			k = tildeKeys[p[0]] | map[byte]Key{'$': Shift, '^': Ctrl, '@': Ctrl | Shift}[final]
		}
	case 'a', 'b', 'c', 'd':
		k = Shift | letterKey(final-'a'+'A')
	case 'u':
		k = codeKey(p[0])
	case 'Z':
		k = Shift | KeyTab
	default:
		if final != 'R' || p[0] <= 1 { // otherwise it is not F3 but the position of the cursor
			k = letterKey(final)
		}
	}
	if m := Key(p[1] - 1); p[1] > 0 {
		if m&0x38 != 0 { // Super, Hyper or Meta: not ours to interpret
			return Event{}
		}
		if final == 'u' {
			// Kitty names the key without Shift and in the current layout,
			// then the character with Shift, then the key on a US keyboard.
			if m&4 != 0 && k >= utf8.RuneSelf && k < KeyEsc && alt[2] > ' ' && alt[2] < 0x7f {
				k = Key(alt[2]) // so that Ctrl+C works with Cyrillic letters
			} else if m&5 == 1 && codeKey(alt[1]).Rune() != 0 {
				k, m = Key(alt[1]), m&^1
			}
		}
		k |= m&1*Shift | m>>1&1*Alt | m>>2&1*Ctrl
	}
	if k&^mods == 0 {
		return Event{}
	}
	switch c := k &^ mods; { // there is more than one way to say it
	case k&Ctrl != 0 && c < KeyEsc:
		k = k&mods | Key(unicode.ToLower(rune(c)))
	case k&(Shift|Ctrl) == Shift && c >= 'a' && c <= 'z':
		k = k&^Shift - 'a' + 'A'
	case k&(Shift|Ctrl) == Shift && c < KeyEsc:
		k &^= Shift
	}
	return press(k)
}

var tildeKeys = [...]Key{
	1: KeyHome, KeyInsert, KeyDelete, KeyEnd, KeyPgUp, KeyPgDn, KeyHome, KeyEnd,
	11: KeyF1, KeyF2, KeyF3, KeyF4, KeyF5,
	17: KeyF6, KeyF7, KeyF8, KeyF9, KeyF10,
	23: KeyF11, KeyF12,
}

// codeKey maps a code point as sent by the kitty keyboard protocol.
func codeKey(c int) Key {
	switch {
	case c == 9:
		return KeyTab
	case c == 13:
		return KeyEnter
	case c == 27:
		return KeyEsc
	case c == 8, c == 127:
		return KeyBackspace
	case c >= 57399 && c < 57399+len(keypad):
		return keypad[c-57399]
	case c < ' ', c >= 0x80 && c < 0xa0, c >= 0xd800 && c < 0xf900, c > utf8.MaxRune:
		return 0
	}
	return Key(c)
}

var keypad = [...]Key{
	'0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '.', '/', '*', '-', '+',
	KeyEnter, '=', ',', KeyLeft, KeyRight, KeyUp, KeyDown, KeyPgUp, KeyPgDn,
	KeyHome, KeyEnd, KeyInsert, KeyDelete,
}

func mouse(p [4]int, release bool) Event {
	b := p[0]
	ev := Event{Kind: EventMouse, X: p[1] - 1, Y: p[2] - 1}
	switch {
	case b >= 128 || p[1] < 1 || p[2] < 1:
		return Event{} // extra buttons
	case b&64 != 0:
		ev.Key = WheelUp + Key(b&3)
	case release:
		ev.Key = MouseRelease
	case b&3 == 3:
		return Event{} // motion without a button
	case b&32 != 0:
		ev.Key = MouseDrag
	default:
		ev.Key = MouseLeft + Key(b&3)
	}
	m := Key(b)
	ev.Key |= m>>2&1*Shift | m>>3&1*Alt | m>>4&1*Ctrl
	return ev
}
