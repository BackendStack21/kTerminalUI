// Hello is the smallest useful program.
package main

import (
	"log"

	ktui "github.com/BackendStack21/kTerminalUI"
)

func main() {
	t, err := ktui.Open(ktui.Options{})
	if err != nil {
		log.Fatal(err)
	}
	last := ktui.Key(0)

	err = t.Run(func(v ktui.View) {
		box := v.Center(40, 5).Box(ktui.Rounded, ktui.Style{Fg: ktui.Cyan}, "ktui")
		box.PrintCenter(0, ktui.Style{Attr: ktui.Bold}, "Hello, 世界 👋")
		if last != 0 {
			box.PrintCenter(1, ktui.Style{}, "You pressed "+last.String())
		}
		box.PrintCenter(2, ktui.Style{Attr: ktui.Dim}, "q to quit")
	}, func(ev ktui.Event) bool {
		if ev.Key != 0 {
			last = ev.Key
		}
		return ev.Key != 'q'
	})
	if err != nil {
		log.Fatal(err)
	}
}
