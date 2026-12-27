package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/doc"
	"go/doc/comment"
	"go/parser"
	"go/printer"
	"go/scanner"
	"go/token"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// api is the documentation of the package, taken from its source.
type api struct {
	fset *token.FileSet
	pkg  *doc.Package
	seen map[string]bool // what is on the page already
}

func readAPI(dir string) (*api, error) {
	a := &api{fset: token.NewFileSet(), seen: map[string]bool{}}
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, "_darwin.go") {
			continue
		}
		f, err := parser.ParseFile(a.fset, name, nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	a.pkg, err = doc.NewFromFiles(a.fset, files, module)
	return a, err
}

var pre = regexp.MustCompile(`(?s)<pre>.*?\n</pre>`)

// text renders a doc comment.
func (a *api) text(s string) string {
	p := a.pkg.Printer()
	p.HeadingLevel = 5
	p.DocLinkURL = func(l *comment.DocLink) string {
		if l.ImportPath != "" {
			return "https://pkg.go.dev/" + l.ImportPath + "#" + l.Name
		}
		if l.Recv != "" {
			return "#" + strings.TrimPrefix(l.Recv, "*") + "." + l.Name
		}
		return "#" + l.Name
	}
	return pre.ReplaceAllStringFunc(string(p.HTML(a.pkg.Parser().Parse(s))), func(m string) string {
		return "<pre>" + highlight(html.UnescapeString(m[len("<pre>"):len(m)-len("\n</pre>")])) + "</pre>"
	})
}

func (a *api) print(node any) string {
	var b bytes.Buffer
	if err := (&printer.Config{Mode: printer.UseSpaces, Tabwidth: 4}).Fprint(&b, a.fset, node); err != nil {
		panic(err)
	}
	return b.String()
}

// typ renders a type with everything that belongs to it.
func (a *api) typ(name string) string {
	for _, t := range a.pkg.Types {
		if t.Name != name {
			continue
		}
		a.seen[name] = true
		var b strings.Builder
		fmt.Fprintf(&b, `<article class="type" id="%s"><h4><span>type</span> %[1]s%s</h4>%s`, name, a.where(t.Decl), a.text(t.Doc))
		b.WriteString(a.decl(t.Decl))
		for _, c := range append(t.Consts, t.Vars...) {
			b.WriteString(a.values(c))
		}
		for _, f := range t.Funcs {
			b.WriteString(a.fn(f, ""))
		}
		for _, f := range t.Methods {
			b.WriteString(a.fn(f, name+"."))
		}
		return b.String() + "</article>"
	}
	panic("no type " + name)
}

// where links to the source of a declaration.
func (a *api) where(n ast.Node) string {
	p := a.fset.Position(n.Pos())
	return fmt.Sprintf(` <a href="%s%s#L%d">%[2]s:%[3]d</a>`, source, filepath.Base(p.Filename), p.Line)
}

// decl renders a type declaration. The fields of a struct become a table, since
// aligning comments with blanks takes a monospaced font.
func (a *api) decl(d *ast.GenDecl) string {
	spec := d.Specs[0].(*ast.TypeSpec)
	st, ok := spec.Type.(*ast.StructType)
	if !ok {
		return `<pre>` + highlight("type "+spec.Name.Name+" "+a.print(spec.Type)) + `</pre>`
	}
	var b strings.Builder
	for _, f := range st.Fields.List {
		var names []string
		for _, n := range f.Names {
			names = append(names, n.Name)
		}
		if len(names) == 0 {
			names = []string{"<i>embeds</i>"}
		}
		note := strings.TrimSpace(f.Doc.Text() + " " + f.Comment.Text())
		fmt.Fprintf(&b, "<tr><th>%s</th><td><code>%s</code></td><td>%s</td></tr>", strings.Join(names, ", "), highlight(a.print(f.Type)), inline(a.text(note)))
	}
	if b.Len() == 0 {
		return ""
	}
	return `<div class="wide"><table class="fields">` + b.String() + "</table></div>"
}

// inline removes the paragraph around a short text.
func inline(s string) string {
	s = strings.TrimSpace(s)
	if strings.Count(s, "<p>") == 1 {
		s = strings.TrimPrefix(s, "<p>")
	}
	return s
}

// values renders constants or variables.
func (a *api) values(v *doc.Value) string {
	var names []string
	for _, s := range v.Decl.Specs {
		s := s.(*ast.ValueSpec)
		note := strings.TrimSpace(s.Comment.Text())
		for _, n := range s.Names {
			if n.IsExported() {
				a.seen[n.Name] = true
				name := `<b id="` + n.Name + `">` + n.Name + "</b>"
				if note != "" {
					name += " <small>" + html.EscapeString(note) + "</small>"
				}
				names = append(names, "<li>"+name)
			}
		}
	}
	if names == nil {
		return ""
	}
	return a.text(v.Doc) + `<ul class="values">` + strings.Join(names, "") + "</ul>"
}

// fn renders a function or a method.
func (a *api) fn(f *doc.Func, prefix string) string {
	a.seen[prefix+f.Name] = true
	d := *f.Decl
	d.Doc, d.Body = nil, nil
	return fmt.Sprintf(`<div class="fn" id="%s%s"><pre>%s</pre><div>%s</div></div>`, prefix, f.Name, highlight(a.print(&d)), a.text(f.Doc))
}

func (a *api) function(name string) string {
	for _, f := range a.pkg.Funcs {
		if f.Name == name {
			return a.fn(f, "")
		}
	}
	panic("no function " + name)
}

// vars renders the group of variables that name is in.
func (a *api) vars(name string) string {
	for _, v := range a.pkg.Vars {
		for _, n := range v.Names {
			if n == name {
				return `<div class="fn">` + a.values(v) + "</div>"
			}
		}
	}
	panic("no variable " + name)
}

// missing lists what is exported but not on the page.
func (a *api) missing() (list []string) {
	add := func(name string) {
		if !a.seen[name] {
			list = append(list, name)
		}
	}
	for _, f := range a.pkg.Funcs {
		add(f.Name)
	}
	for _, v := range append(a.pkg.Consts, a.pkg.Vars...) {
		for _, n := range v.Names {
			if ast.IsExported(n) {
				add(n)
			}
		}
	}
	for _, t := range a.pkg.Types {
		add(t.Name)
	}
	sort.Strings(list)
	return list
}

// highlight marks up Go code. Every line is an element, which knows its indentation, so
// that what does not fit continues where the line began.
func highlight(src string) string {
	lines := strings.Split(tokens(src), "\n")
	if len(lines) == 1 {
		return lines[0]
	}
	for i, l := range lines {
		n := len(l) - len(strings.TrimLeft(l, "\t"))
		attr := ""
		if n > 0 {
			attr = fmt.Sprintf(` style="--n:%d"`, n)
		}
		lines[i] = "<span" + attr + ">" + l + "\n</span>"
	}
	return strings.Join(lines, "")
}

// The quotes of the font lean, also those of ASCII. In code they are drawn upright.
var quotes = strings.NewReplacer("&#34;", "<q>&#34;</q>", "&#39;", `<q class="s">&#39;</q>`)

func tokens(src string) string {
	var s scanner.Scanner
	fset := token.NewFileSet()
	file := fset.AddFile("", -1, len(src))
	s.Init(file, []byte(src), func(token.Position, string) {}, scanner.ScanComments)
	var b strings.Builder
	at := 0
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		i := file.Offset(pos)
		if tok == token.SEMICOLON && lit == "\n" {
			continue
		}
		if lit == "" {
			lit = tok.String()
		}
		if gap := src[at:i]; at > 0 && strings.Trim(gap, " ") == "" && gap != "" {
			b.WriteByte(' ') // columns do not line up without a monospaced font
		} else {
			b.WriteString(html.EscapeString(gap))
		}
		at = i + len(lit)
		tag := ""
		switch {
		case tok == token.COMMENT:
			tag = "i"
		case tok.IsKeyword():
			tag = "b"
		case tok == token.STRING, tok == token.CHAR:
			tag = "u"
		}
		if tag == "" {
			b.WriteString(html.EscapeString(lit))
			if tok == token.LPAREN && !strings.HasPrefix(src[at:], ")") {
				b.WriteString("<wbr>")
			}
		} else {
			lit = html.EscapeString(lit)
			if tag == "u" {
				lit = quotes.Replace(lit)
			}
			open := tag
			if tag == "u" && len(lit) < 40 {
				open += ` class="n"` // stays in one piece
			}
			b.WriteString("<" + open + ">" + lit + "</" + tag + ">")
		}
	}
	return b.String() + html.EscapeString(src[at:])
}

// snippets returns the parts of a file between comments "show NAME" and "end".
func snippets(name string) (map[string]string, error) {
	src, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	cur := ""
	for _, line := range strings.Split(string(src), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "// show "):
			cur = t[len("// show "):]
		case t == "// end":
			cur = ""
		case cur != "":
			out[cur] += line + "\n"
		}
	}
	for k, s := range out { // remove the common indentation
		lines, least := strings.Split(strings.TrimRight(s, "\n"), "\n"), 99
		for _, l := range lines {
			if l != "" {
				least = min(least, len(l)-len(strings.TrimLeft(l, "\t")))
			}
		}
		for i, l := range lines {
			lines[i] = l[min(least, len(l)):]
		}
		out[k] = strings.Join(lines, "\n")
	}
	return out, nil
}
