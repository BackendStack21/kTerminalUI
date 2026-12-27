package main

import "github.com/gdamore/tcell/v3"

func main() {
	s, err := tcell.NewScreen()
	if err == nil {
		err = s.Init()
	}
	if err != nil {
		panic(err)
	}
	defer s.Fini()
	for {
		s.Clear()
		s.PutStr(0, 0, "Hello, q quits")
		s.Show()
		if ev, ok := (<-s.EventQ()).(*tcell.EventKey); ok && ev.Str() == "q" {
			return
		}
	}
}
