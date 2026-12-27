package main

import (
	"bytes"
	"os"
	"testing"
)

// The page in the repository is the one that the source makes.
func TestUpToDate(t *testing.T) {
	want, err := build("../..")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../docs/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("docs/index.html is out of date, use: go run ./internal/site")
	}
}
