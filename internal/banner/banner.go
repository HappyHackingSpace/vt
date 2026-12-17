// Package banner draws the logo, the version and a quote for the help screen.
package banner

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/internal/logger"
	"github.com/happyhackingspace/vt/internal/ui"
)

// AppVersion is the application version, injected at build time via -ldflags.
var AppVersion = "dev"

const (
	bold   = "1"
	italic = "3"
	gray   = "90"
)

// colorMode says which colors the terminal can show.
type colorMode int

const (
	noColor colorMode = iota
	color256
	trueColor
)

// detectColorMode reads the color support from the environment. A terminal that
// does not announce 24-bit color gets the 256 colors that all of them know.
func detectColorMode(goos string, getenv func(string) string) colorMode {
	switch {
	case getenv("NO_COLOR") != "" || getenv("TERM") == "dumb":
		return noColor
	// The Windows console has 24-bit color but does not set COLORTERM.
	case goos == "windows" || slices.Contains([]string{"truecolor", "24bit"}, getenv("COLORTERM")):
		return trueColor
	}
	return color256
}

// Quote represents a motivational quote with its author.
type Quote struct {
	Text   string
	Author string
}

var quotesList = []Quote{
	{Text: "Pirêze Hayat, Doxrî Yașanmaz.", Author: "Pișo Meheme"},
	{Text: "Talk is cheap. Show me the code.", Author: "Linus Torvalds"},
	{Text: "Given enough eyeballs, all bugs are shallow.", Author: "Eric S. Raymond"},
	{Text: "The quieter you become, the more you are able to hear.", Author: "Anonymous"},
	{Text: "Hack the planet!", Author: "Hackers (1995)"},
	{Text: "Code is poetry.", Author: "WP Community"},
	{Text: "Think like a hacker, act like an engineer.", Author: "Security Community"},
	{Text: "Open source is power.", Author: "Open Source Advocates"},
	{Text: "Information wants to be free.", Author: "Stewart Brand"},
}

type rgb [3]float64

// Colors of the brand mark, assets/brand/onion-cross-dark.svg.
var (
	cream = rgb{239, 228, 201}
	ink   = rgb{15, 18, 23}
	red   = rgb{232, 56, 74}
)

// logoSize is the width of the logo of the help screen in columns. One text row
// shows two pixel rows, so a size must be even.
const logoSize = 20

// logoAt returns the color of the brand mark at a point of its 48x48 SVG
// canvas. It returns false outside the onion. The mark has three rings. Here it
// has two wider ones, because three blur at this size.
func logoAt(x, y float64) (rgb, bool) {
	// All circles have their center on the diagonal.
	distance := func(center float64) float64 { return math.Hypot(x-center, y-center) }

	if distance(24) > 18 {
		return rgb{}, false
	}
	if distance(25.4) <= 3.5 {
		return red, true
	}
	for _, ring := range []struct{ center, radius, width float64 }{
		{24, 13, 2.5}, {24.8, 7.4, 2.4},
	} {
		if math.Abs(distance(ring.center)-ring.radius) <= ring.width/2 {
			return ink, true
		}
	}
	return cream, true
}

// logoPixel returns the average color of one pixel of the scaled logo, and
// false when most of the pixel is outside the onion.
func logoPixel(size, column, row int) (rgb, bool) {
	const samples = 8
	// The onion fills the SVG canvas from 6 to 42.
	point := func(pixel, sample int) float64 {
		return 6 + 36*(float64(pixel)+(float64(sample)+0.5)/samples)/float64(size)
	}

	var sum rgb
	inside := 0
	for i := range samples {
		for j := range samples {
			if c, ok := logoAt(point(column, i), point(row, j)); ok {
				inside++
				for k := range sum {
					sum[k] += c[k]
				}
			}
		}
	}
	if inside < samples*samples/2 {
		return rgb{}, false
	}
	for k := range sum {
		sum[k] /= float64(inside)
	}
	return sum, true
}

// logoCell returns one character that shows two pixels, one above the other.
func logoCell(size, column, row int, mode colorMode) string {
	top, hasTop := logoPixel(size, column, row)
	bottom, hasBottom := logoPixel(size, column, row+1)
	if mode == noColor {
		// Only the bright pixels are drawn, so the rings stay visible.
		hasTop, hasBottom = hasTop && top[0] > 127, hasBottom && bottom[0] > 127
	}
	switch {
	case hasTop && hasBottom && mode == noColor:
		return "█"
	case hasTop && hasBottom:
		return style(mode, color(38, top, mode)+";"+color(48, bottom, mode), "▀")
	case hasTop:
		return style(mode, color(38, top, mode), "▀")
	case hasBottom:
		return style(mode, color(38, bottom, mode), "▄")
	}
	return " "
}

// style wraps text in an escape sequence, or returns it as it is without color.
func style(mode colorMode, code, text string) string {
	if mode == noColor {
		return text
	}
	return "\033[" + code + "m" + text + "\033[0m"
}

// color returns the escape code of a foreground (38) or background (48) color.
func color(layer int, c rgb, mode colorMode) string {
	if mode == trueColor {
		return fmt.Sprintf("%d;2;%.0f;%.0f;%.0f", layer, c[0], c[1], c[2])
	}
	return fmt.Sprintf("%d;5;%d", layer, nearest256(c))
}

// nearest256 returns the closest color of the 256-color palette. It skips the
// first 16, which every terminal theme changes.
func nearest256(c rgb) int {
	best, bestDistance := 0, math.Inf(1)
	for i := 16; i < 256; i++ {
		var p rgb
		if i >= 232 {
			gray := float64(8 + 10*(i-232))
			p = rgb{gray, gray, gray}
		} else {
			levels := [6]float64{0, 95, 135, 175, 215, 255}
			p = rgb{levels[(i-16)/36], levels[(i-16)/6%6], levels[(i-16)%6]}
		}
		// The last two terms compare the hue: without them cream becomes pink.
		distance := 0.0
		for _, d := range []float64{
			c[0] - p[0], c[1] - p[1], c[2] - p[2],
			(c[0] - c[1]) - (p[0] - p[1]), (c[1] - c[2]) - (p[1] - p[2]),
		} {
			distance += d * d
		}
		if distance < bestDistance {
			best, bestDistance = i, distance
		}
	}
	return best
}

// Logo returns the lines of the logo, size columns wide and half as many lines
// high, in the colors of the terminal. The size must be even.
func Logo(size int) []string {
	return logo(size, detectColorMode(runtime.GOOS, os.Getenv))
}

func logo(size int, mode colorMode) []string {
	lines := make([]string, size/2)
	for line := range lines {
		for column := range size {
			lines[line] += logoCell(size, column, 2*line, mode)
		}
	}
	return lines
}

// render returns the logo with the name and version next to it and a random
// quote below it. In a terminal of width columns it cuts a version that does not
// fit, and leaves out the logo when the text next to it has no room. A width of
// 0 means no limit.
func render(mode colorMode, width int) string {
	const textColumn, textWidth = 2 + logoSize + 3, len("https://vulnerabletarget.com")
	version := AppVersion
	if room := width - textColumn - len("vt "); width > 0 && len(version) > room {
		version = version[:max(room, 0)]
	}
	text := map[int]string{
		2: style(mode, bold, "vt") + " " + version,
		3: style(mode, gray, "Vulnerable Target"),
		5: style(mode, gray, "Spin up vulnerable targets"),
		6: style(mode, gray, "from your terminal"),
		7: style(mode, gray, "https://vulnerabletarget.com"),
	}

	var b strings.Builder
	if width > 0 && width < textColumn+textWidth {
		return style(mode, bold, "vt") + " " + AppVersion + "\n"
	}
	for line, drawn := range logo(logoSize, mode) {
		b.WriteString("  " + drawn)
		if text[line] != "" {
			b.WriteString("   " + text[line])
		}
		b.WriteString("\n")
	}

	quote := quotesList[rand.IntN(len(quotesList))] // #nosec G404 -- decorative
	quoted := ui.Wrap(quote.Text+" — "+quote.Author, width, 2)
	fmt.Fprintf(&b, "\n  %s\n", style(mode, italic, quoted))
	return b.String()
}

// Print writes the banner to stderr when both stderr and stdout are terminals.
// With stdout in a pipe the banner would mix with a pager, and on Windows
// go-pretty turns on escape sequences only when stdout is a console.
func Print() {
	if logger.IsTerminal(os.Stderr) && logger.IsTerminal(os.Stdout) {
		fmt.Fprintln(os.Stderr, render(detectColorMode(runtime.GOOS, os.Getenv), ui.Width(os.Stderr)))
	}
}
