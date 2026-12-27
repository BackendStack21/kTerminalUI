package main

import (
	"image/png"
	"os"
	"testing"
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
