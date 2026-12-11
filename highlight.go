package main

import (
	"bytes"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
)

// Code blocks are highlighted with CSS classes rather than inline colors, so they follow the
// page's theme: highlightCSS scopes a dark palette to the default theme and a light one to
// [data-theme="light"], so neither leaks into the other.
const (
	darkHighlightStyle  = "github-dark"
	lightHighlightStyle = "github"
)

func newHighlighting() goldmark.Extender {
	return highlighting.NewHighlighting(highlighting.WithFormatOptions(chromahtml.WithClasses(true)))
}

var cssRule = regexp.MustCompile(`^(?:/\* (\w+) \*/ )?(\S[^{]*?) \{ (.*) \}$`)

// styleCSS renders a Chroma style's token rules, each selector prefixed with scope. The
// wrapper's rules are dropped: code blocks keep styles.css's background and the page's text
// color, so plain code is readable in either theme.
func styleCSS(style *chroma.Style, scope string) string {
	var buf bytes.Buffer
	if err := chromahtml.New(chromahtml.WithClasses(true)).WriteCSS(&buf, style); err != nil {
		return ""
	}
	var out strings.Builder
	for _, line := range strings.Split(buf.String(), "\n") {
		m := cssRule.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || m[1] == "Background" || m[1] == "PreWrapper" {
			continue
		}
		selector, body := m[2], m[3]
		var scoped []string
		for _, s := range strings.Split(selector, ",") {
			scoped = append(scoped, scope+strings.TrimSpace(s))
		}
		out.WriteString(strings.Join(scoped, ", ") + " { " + body + " }\n")
	}
	return out.String()
}

var highlightCSS = sync.OnceValue(func() string {
	return "/* Code highlighting, generated from Chroma's " + darkHighlightStyle + " and " +
		lightHighlightStyle + " styles */\n" +
		styleCSS(styles.Get(darkHighlightStyle), `:root:not([data-theme="light"]) `) +
		styleCSS(styles.Get(lightHighlightStyle), `[data-theme="light"] `)
})

func handleHighlightCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(highlightCSS()))
}
