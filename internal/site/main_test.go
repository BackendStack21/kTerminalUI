package main

import (
	"image/png"
	"os"
	"strings"
	"testing"

	ktui "github.com/BackendStack21/kTerminalUI"
)

// The site in the repository is the one that the source makes.
func TestUpToDate(t *testing.T) {
	want, err := build("../..")
	if err != nil {
		t.Fatal(err)
	}
	delete(want, "card.html")
	for name, s := range want {
		if got, err := os.ReadFile("../../docs/" + name); err != nil || string(got) != s {
			t.Errorf("docs/%s is out of date, use: go run ./internal/site", name)
		}
	}
}

// Pages that link to the site expect the size that it states.
func TestPictures(t *testing.T) {
	for name, size := range map[string][2]int{"card.png": {1200, 630}, "icon.png": {180, 180}} {
		f, err := os.Open("../../docs/" + name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if c, err := png.DecodeConfig(f); err != nil || c.Width != size[0] || c.Height != size[1] {
			t.Errorf("%s: %d by %d, %v", name, c.Width, c.Height, err)
		}
	}
}

func TestHints(t *testing.T) {
	text, err := os.ReadFile("../../docs/llms-full.txt")
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(text), "\n") {
		if strings.Count(line, "[") != strings.Count(line, "]") && !strings.Contains(line, "'['") && !strings.Contains(line, "']'") {
			t.Errorf("line %d: %s", i+1, line)
		}
		if strings.Contains(line, `"\\t"`) {
			t.Errorf("line %d: %s", i+1, line)
		}
	}
}

// What the examples draw must not depend on what the frame before has left behind.
func TestSameFrameTwice(t *testing.T) {
	for _, d := range demos(t.TempDir()) {
		switch d.id {
		case "spinner", "progress", "stopwatch":
			continue // time passes
		}
		for i, st := range append([]step{{}}, d.script...) {
			if st.do != nil {
				st.do()
			} else if st.ev.Kind != 0 {
				d.handle(st.ev)
			}
			a, b := ktui.NewScreen(d.w, d.h), ktui.NewScreen(d.w, d.h)
			d.draw(a.View())
			d.draw(b.View())
			if a.String() != b.String() {
				t.Errorf("step %d of %s is first\n%s\nand then\n%s", i, d.id, a, b)
				break
			}
		}
	}
}
