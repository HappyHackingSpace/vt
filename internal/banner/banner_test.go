package banner

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

// TestRender checks in each color mode that the banner holds the version and
// stays small: no line wraps at 80 columns. Without color it has no escape code.
func TestRender(t *testing.T) {
	escape := regexp.MustCompile("\033\\[[0-9;]*m")
	for mode, code := range map[colorMode]string{noColor: "", color256: "\033[38;5;", trueColor: "\033[38;2;"} {
		banner := render(mode, 0)
		assert.Contains(t, banner, code)
		if mode == noColor {
			assert.NotContains(t, banner, "\033")
		}

		plain := escape.ReplaceAllString(banner, "")
		assert.Contains(t, plain, AppVersion)
		lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
		assert.Len(t, lines, 12)
		for _, line := range lines {
			assert.LessOrEqual(t, utf8.RuneCountInString(line), 80, "%q", line)
		}
	}
}

// TestRenderFitsTheTerminal checks that no line wraps: a wrapped line breaks the
// logo.
func TestRenderFitsTheTerminal(t *testing.T) {
	original := AppVersion
	t.Cleanup(func() { AppVersion = original })
	AppVersion = "v0.0.14-0.20261217141226-e1a850ca83a3+dirty"

	for _, width := range []int{54, 60, 80} {
		for range 50 { // the quote is random
			for line := range strings.Lines(render(noColor, width)) {
				assert.LessOrEqual(t, utf8.RuneCountInString(strings.TrimSuffix(line, "\n")), width, line)
			}
		}
	}
	assert.Equal(t, "vt "+AppVersion+"\n", render(noColor, 40), "no room for the logo")
}

func TestDetectColorMode(t *testing.T) {
	for _, tt := range []struct {
		goos string
		env  map[string]string
		want colorMode
	}{
		{"linux", map[string]string{"TERM": "xterm-256color"}, color256},
		{"linux", map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"}, trueColor},
		{"linux", map[string]string{"COLORTERM": "24bit"}, trueColor},
		{"linux", map[string]string{"TERM": "dumb", "COLORTERM": "truecolor"}, noColor},
		{"windows", nil, trueColor},
		{"windows", map[string]string{"NO_COLOR": "1"}, noColor},
	} {
		assert.Equal(t, tt.want, detectColorMode(tt.goos, func(key string) string { return tt.env[key] }), "%v", tt)
	}
}

func TestNearest256(t *testing.T) {
	assert.Equal(t, 16, nearest256(rgb{0, 0, 0}))
	assert.Equal(t, 196, nearest256(rgb{255, 0, 0}))
	assert.Equal(t, 230, nearest256(cream), "pale yellow, not the pink 224")
	assert.Equal(t, 244, nearest256(rgb{128, 128, 128}))
}

// TestLogo checks that a small logo has the size that the caller plans for.
func TestLogo(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	lines := Logo(10)
	assert.Len(t, lines, 5)
	for _, line := range lines {
		assert.Equal(t, 10, utf8.RuneCountInString(line))
	}
}

// TestLogoColors checks one point of each part of the brand mark.
func TestLogoColors(t *testing.T) {
	for name, tt := range map[string]struct {
		x, y float64
		want rgb
	}{
		"skin":                {24, 7, cream},
		"outer ring":          {24, 11, ink},
		"core is off-centre":  {28.5, 25.4, red},
		"same distance, left": {19.5, 24, cream},
	} {
		got, ok := logoAt(tt.x, tt.y)
		assert.True(t, ok, name)
		assert.Equal(t, tt.want, got, name)
	}
	_, ok := logoAt(6, 6)
	assert.False(t, ok, "the corner is transparent")
}
