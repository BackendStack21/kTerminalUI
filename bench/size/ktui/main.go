// The same minimal program with each library, to compare binary sizes.
package main

import ktui "github.com/BackendStack21/kTerminalUI"

func main() {
	t, err := ktui.Open(ktui.Options{})
	if err != nil {
		panic(err)
	}
	t.Run(func(v ktui.View) { v.Print(0, 0, ktui.Style{}, "Hello, q quits") },
		func(ev ktui.Event) bool { return ev.Key != 'q' })
}
