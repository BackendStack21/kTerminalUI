// Package ktui is a small and fast terminal user interface library without
// dependencies, for Linux and macOS.
//
// It is immediate mode: a program consists of a function that draws the whole
// screen from its current state, and one that changes the state when something
// happens. [Term.Run] calls them in turn. Drawing everything every time is
// cheap, and only what changed is sent to the terminal.
//
//	t, err := ktui.Open(ktui.Options{})
//	if err != nil {
//		log.Fatal(err)
//	}
//	n := 0
//	err = t.Run(func(v ktui.View) {
//		in := v.Center(30, 3).Box(ktui.Rounded, ktui.Style{Fg: ktui.Cyan}, "counter")
//		in.PrintCenter(0, ktui.Style{Attr: ktui.Bold}, strconv.Itoa(n))
//	}, func(ev ktui.Event) bool {
//		switch ev.Key {
//		case ktui.KeyUp:
//			n++
//		case ktui.KeyDown:
//			n--
//		case 'q', ktui.Ctrl | 'c':
//			return false
//		}
//		return true
//	})
//
// Everything is drawn through a [View], a clipped rectangle of the screen. All
// drawing and event handling happens on one goroutine; others hand it their
// results with [Term.Post].
//
// The zero values of components are ready to use. Do not copy one that has been
// drawn: both would use the same memory.
package ktui
