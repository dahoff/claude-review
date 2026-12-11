package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHighlightCSS(t *testing.T) {
	css := highlightCSS()

	// Keywords get a color in each theme, each palette scoped to its own theme
	assert.Regexp(t, `(?m)^:root:not\(\[data-theme="light"\]\) \.chroma \.k \{ color: #`, css)
	assert.Regexp(t, `(?m)^\[data-theme="light"\] \.chroma \.k \{ color: #`, css)

	// Every rule is scoped, and none sets the block's own colors: it keeps the page's
	for _, line := range strings.Split(strings.TrimSpace(css), "\n")[1:] {
		assert.True(t, strings.HasPrefix(line, ":root:not(") || strings.HasPrefix(line, `[data-theme="light"] `), line)
		assert.NotRegexp(t, `\.chroma \{|\.bg \{`, line)
	}
}

func TestRenderMarkdown_HighlightsWithClasses(t *testing.T) {
	src := []byte("```go\nfunc main() {}\n```\n")
	for _, render := range []func([]byte) ([]byte, error){RenderMarkdown, RenderMarkdownWithLineNumbers} {
		html, err := render(src)
		require.NoError(t, err)
		assert.Contains(t, string(html), `class="chroma"`)
		assert.Contains(t, string(html), `<span class="kd">func</span>`)
		assert.NotContains(t, string(html), "style=", "colors come from highlight.css, not inline styles")
	}
}
