package bench

import (
	"bytes"
	"fmt"
	"html"
	"math/rand"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	ktui "github.com/BackendStack21/kTerminalUI"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var (
	commonTab   = regexp.MustCompile(`(?m)^\t*(([-+]|\d\.)\t)?`)
	emptyItem   = regexp.MustCompile(`([-+]|\d\.)[ \t]*\n[ \t]*\n[ \t]`)
	markdownTag = regexp.MustCompile(`(?s)<[^>]*>`)
	sequence    = regexp.MustCompile(`\x1b\[([?0-9;]*)([a-zA-Z])`)
	attribute   = regexp.MustCompile(`(href|alt|src|start)="([^"]*)"`)
)

// shownBy returns the characters that ktui shows for source, other than blanks and lines,
// each after letters for how it looks.
func shownBy(source string) string {
	m := ktui.Markdown{Heading: ktui.Style{Fg: ktui.Green}, Link: ktui.Style{Bg: ktui.Red}, Code: ktui.Style{Fg: ktui.Blue}, Line: ktui.Style{Fg: ktui.Yellow}}
	s := ktui.NewScreen(300, 400)
	m.Draw(s.View(), source)
	out := string(s.Render(nil))
	var b strings.Builder
	look, bold, italic, strike, fg, bg := "", "", "", "", "", ""
	for out != "" {
		at := sequence.FindStringSubmatchIndex(out)
		if at == nil {
			at = []int{len(out), len(out), 0, 0, 0, 0}
		}
		for _, r := range out[:at[0]] {
			if fg == "@" && strings.ContainsRune("─│┼", r) {
				continue
			}
			if r > ' ' && r != '•' {
				fmt.Fprintf(&b, "%s%c ", look, r)
			}
		}
		if at[1] > at[0] && out[at[4]:at[5]] == "m" {
			for _, code := range strings.Split(out[at[2]:at[3]], ";") {
				switch n, _ := strconv.Atoi(code); {
				case n == 0:
					bold, italic, strike, fg, bg = "", "", "", "", ""
				case n == 1:
					bold = "B"
				case n == 3:
					italic = "I"
				case n == 9:
					strike = "S"
				case n >= 30 && n < 40:
					fg = map[int]string{32: "H", 33: "@", 34: "C"}[n]
				case n >= 40:
					bg = map[int]string{41: "L"}[n]
				}
			}
			if look = bold + fg + italic + bg + strike; fg == "@" {
				look = fg // the address of a link
			}
		}
		out = out[at[1]:]
	}
	return b.String()
}

func sorted(look string) (all string) {
	for _, c := range "BCHILS" {
		if strings.ContainsRune(look, c) {
			all += string(c)
		}
	}
	return all
}

// meant returns the same according to goldmark.
func meant(t *testing.T, source string) string {
	var out bytes.Buffer
	if err := goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough)).Convert([]byte(source), &out); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	depth := map[string]int{}
	var numbers []int
	add := func(s, more string) {
		look := more
		for tag, n := range depth {
			if n > 0 {
				look += tag
			}
		}
		if look = sorted(look); strings.Contains(look, "C") {
			look = strings.ReplaceAll(look, "H", "") // both are colours
		}
		for _, r := range html.UnescapeString(s) {
			if r > ' ' {
				fmt.Fprintf(&b, "%s%c ", look, r)
			}
		}
	}
	type link struct {
		address, text string
	}
	var links []link // that this is in
	s := out.String()
	for s != "" {
		at := markdownTag.FindStringIndex(s)
		if at == nil {
			at = []int{len(s), len(s)}
		}
		if s[:at[0]] != "" {
			add(s[:at[0]], "")
			for i := range links {
				links[i].text += html.UnescapeString(strings.ReplaceAll(s[:at[0]], "\n", " "))
			}
		}
		tag := s[at[0]:at[1]]
		s = s[at[1]:]
		attrs := map[string]string{}
		for _, m := range attribute.FindAllStringSubmatch(tag, -1) {
			attrs[m[1]] = m[2]
		}
		name, d := strings.Trim(strings.SplitN(tag, " ", 2)[0], "</>"), 1
		if strings.HasPrefix(tag, "</") {
			d = -1
		}
		switch name {
		case "em":
			depth["I"] += d
		case "strong", "th":
			depth["B"] += d
		case "del":
			depth["S"] += d
		case "code":
			depth["C"] += d
		case "h1", "h2", "h3", "h4", "h5", "h6":
			depth["H"] += d
		case "a":
			if depth["L"] += d; d > 0 {
				address, _ := url.PathUnescape(html.UnescapeString(attrs["href"]))
				links = append(links, link{address: address})
				break
			}
			l := links[len(links)-1]
			if links = links[:len(links)-1]; l.text == "" {
				add(l.address, "L")
			} else if l.address != "" && l.address[0] != '#' && l.address != l.text && l.address != "mailto:"+l.text {
				for _, r := range "(" + l.address + ")" {
					if r > ' ' {
						fmt.Fprintf(&b, "@%c ", r)
					}
				}
			}
		case "img":
			if add(attrs["alt"], "L"); attrs["alt"] == "" {
				add(attrs["src"], "L")
			}
		case "ul":
			if numbers = append(numbers, -1); d < 0 {
				numbers = numbers[:len(numbers)-2]
			}
		case "ol":
			n := 1
			if attrs["start"] != "" {
				n, _ = strconv.Atoi(attrs["start"])
			}
			if numbers = append(numbers, n); d < 0 {
				numbers = numbers[:len(numbers)-2]
			}
		case "li":
			if n := &numbers[len(numbers)-1]; d > 0 && *n >= 0 {
				add(strconv.Itoa(*n)+".", "")
				*n++
			}
		}
	}
	return b.String()
}

// TestMarkdown compares with goldmark what random texts mean. N=50000 has it try that
// many new ones.
func TestMarkdown(t *testing.T) {
	parts := []string{"a", "b", "c", "a\n", "b", "\t", " ", " ", "\n", "\n", "\n\n", "*", "**", "_", "__", "~~", "`", "``", "[", "](u)", "](v \"t\")", "](a)", "](b\\)&amp;)", "](<é f> 't\\'')", "](#d)", "]",
		"- ", "+ ", "1. ", "7. ", "1. a\n", "1.\t", "-\t", "<é", ">", "<xy:c>", "<x:c>", "<a@b>", "(c)", "> ", "# ", "## ", "  ", "    ", "|", "\n\n|a|b|\n|-|-|\n|c\n\n", "\n```\n", "\\", "\n---\n", "\n===\n", "&amp;", "&", "&params;", "<http://x>", ".", "(", ")", "!", "é", "漢"}
	n, _ := strconv.Atoi(os.Getenv("N"))
	seed := time.Now().UnixNano()
	if s, err := strconv.ParseInt(os.Getenv("SEED"), 10, 64); err == nil {
		seed = s
	}
	rnd := rand.New(rand.NewSource(seed))
	bad := 0
	for i := 0; i < max(n, 3000); i++ {
		doc := make([]string, 1+rnd.Intn(14))
		for k := range doc {
			doc[k] = parts[rnd.Intn(len(parts))]
		}
		differ := func(d []string) (string, string, bool) {
			s := strings.Join(d, "")
			a, b := shownBy(s), meant(t, s)
			return a, b, a != b
		}
		if s := strings.Join(doc, ""); strings.Contains(s, "![") || strings.Contains(s, "|- ") || emptyItem.MatchString(s) || strings.Contains(s, "\\\\\\\n") || strings.Contains(s, "\t") && strings.Contains(s, "\n\n") || strings.Contains(commonTab.ReplaceAllString(s, ""), "\t") {
			// Goldmark does not show images, nor does it agree with the specification
			// about lazy tables, what follows an empty item and a blank line, three
			// backslashes at the end of a line, and tabs elsewhere than here.
			continue
		}
		if _, _, d := differ(doc); !d {
			continue
		}
		for k := 0; k < len(doc); k++ { // make it shorter
			less := append(append([]string{}, doc[:k]...), doc[k+1:]...)
			if _, _, d := differ(less); d {
				doc, k = less, -1
			}
		}
		a, b, _ := differ(doc)
		bad++
		t.Errorf("seed %d: %q\n\t is %q\n\tnot %q", seed, strings.Join(doc, ""), a, b)
	}
	t.Logf("%d differ", bad)
}
