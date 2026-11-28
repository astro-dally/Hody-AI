package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// hoodieArt is Hody's mascot, the hoodie with eyes peeking out of the hood,
// as pixel art. Two pixel rows make one terminal line (with "▀" and "▄"),
// so pixels stay square. '.' is empty.
var hoodieArt = []string{
	".........PPPPPP.........",
	".......PPPPPPPPPP.......",
	"......PPPPPPPPPPPP......",
	".....PPPPDDDDDDPPPP.....",
	".....PPPDKKKKKKDPPP.....",
	"....PPPDKKKKKKKKDPPP....",
	"....PPPDKWWKKWWKDPPP....",
	"....PPPDKWKKKWKKDPPP....",
	"....PPPDKKKKKKKKDPPP....",
	".....PPPDKKKKKKDPPP.....",
	"....PPPPPDDDDDDPPPPP....",
	"...PPPPPPPYPPYPPPPPPP...",
	"..PPPPPPPPYPPYPPPPPPPP..",
	"..PPPsPPPPYPPYPPPPsPPP..",
	".PPPPsPPPPYPPYPPPPsPPPP.",
	".PPPPsPPPPYPPYPPPPsPPPP.",
	".PPPPsPPPPYPPYPPPPsPPPP.",
	".PPPPsPDDDYDDYDDDPsPPPP.",
	".PPPPsDDDDDDDDDDDDsPPPP.",
	".PPPPsDDDDDDDDDDDDsPPPP.",
	".DDDPPPPPPPPPPPPPPPPDDD.",
	"....DDDDDDDDDDDDDDDD....",
	".....DDDDDDDDDDDDDD.....",
	"........................",
}

type rgb struct{ r, g, b int }

// The mascot's colours, the same as on the web page.
var artColors = map[byte]rgb{
	'P': {0xff, 0x7a, 0xb5}, // the hoodie
	'D': {0xe8, 0x5c, 0x9c}, // hood rim, pocket, cuffs, hem
	's': {0xc9, 0x44, 0x85}, // seams
	'K': {0x12, 0x0f, 0x26}, // inside the hood
	'W': {0xf3, 0xec, 0xdd}, // eyes
	'Y': {0xff, 0xd1, 0x66}, // drawstrings
}

// art16 approximates them with the 16 basic colours (foreground codes).
var art16 = map[byte]int{'P': 95, 'D': 35, 's': 35, 'K': 30, 'W': 97, 'Y': 93}

type colorMode int

const (
	noColor   colorMode = iota // NO_COLOR, dumb terminals, pipes: no art
	color16                    // the basic palette
	color256                   // TERM=*256color, e.g. macOS Terminal
	trueColor                  // COLORTERM=truecolor, e.g. iTerm2, Ghostty, VS Code
)

// colorModeFor picks the richest colour mode the terminal says it has.
func colorModeFor(w io.Writer) colorMode {
	if !useColor(w) {
		return noColor
	}
	switch ct := strings.ToLower(os.Getenv("COLORTERM")); {
	case ct == "truecolor" || ct == "24bit":
		return trueColor
	case strings.Contains(os.Getenv("TERM"), "256"):
		return color256
	}
	return color16
}

// banner is the greeting shown when hody is run with no command at a
// terminal: the mascot, with the name and what Hody does beside it.
func banner(mode colorMode) string {
	pink, dim, bold, reset := "", "", "", ""
	switch mode {
	case trueColor:
		pink, dim = "\033[38;2;255;122;181m", "\033[38;2;180;173;194m"
	case color256:
		pink, dim = fmt.Sprintf("\033[38;5;%dm", nearest256(artColors['P'])), "\033[38;5;250m"
	case color16:
		pink, dim = "\033[95m", "\033[37m"
	}
	if mode != noColor {
		bold, reset = "\033[1m", "\033[0m"
	}
	text := []string{
		bold + pink + "hody" + reset + " " + dim + version + reset,
		"",
		bold + "Hello! I find out why containers crash." + reset,
		"I only look, never touch.",
		dim + "Your secrets stay hidden from the AI." + reset,
	}
	if mode == noColor {
		return strings.Join(text, "\n") + "\n"
	}
	art := hoodieLines(mode)
	var b strings.Builder
	top := (len(art) - len(text)) / 2
	for i, line := range art {
		b.WriteString("  " + line)
		if j := i - top; j >= 0 && j < len(text) && text[j] != "" {
			b.WriteString("   " + text[j])
		}
		b.WriteString("\n")
	}
	return b.String()
}

// hoodieLines draws the mascot, one string per terminal line.
func hoodieLines(mode colorMode) []string {
	var out []string
	for y := 0; y+1 < len(hoodieArt); y += 2 {
		top, bottom := hoodieArt[y], hoodieArt[y+1]
		var b strings.Builder
		for x := 0; x < len(top); x++ {
			t, u := top[x], bottom[x]
			switch {
			case t == '.' && u == '.':
				b.WriteByte(' ')
				continue
			case u == '.':
				b.WriteString(paint(mode, t, false) + "▀")
			case t == '.':
				b.WriteString(paint(mode, u, false) + "▄")
			default:
				b.WriteString(paint(mode, t, false) + paint(mode, u, true) + "▀")
			}
			b.WriteString("\033[0m")
		}
		out = append(out, b.String())
	}
	return out
}

// paint is the escape sequence for one pixel colour, as foreground or
// background.
func paint(mode colorMode, c byte, background bool) string {
	layer := 38
	if background {
		layer = 48
	}
	switch mode {
	case trueColor:
		k := artColors[c]
		return fmt.Sprintf("\033[%d;2;%d;%d;%dm", layer, k.r, k.g, k.b)
	case color256:
		return fmt.Sprintf("\033[%d;5;%dm", layer, nearest256(artColors[c]))
	}
	code := art16[c]
	if background {
		code += 10
	}
	return fmt.Sprintf("\033[%dm", code)
}

// nearest256 maps a colour to the closest entry of the xterm 256-colour
// palette: the 6x6x6 cube (16-231) or the grey ramp (232-255).
func nearest256(c rgb) int {
	levels := []int{0, 95, 135, 175, 215, 255}
	near := func(v int) int {
		best := 0
		for i, l := range levels {
			if abs(v-l) < abs(v-levels[best]) {
				best = i
			}
		}
		return best
	}
	r, g, b := near(c.r), near(c.g), near(c.b)
	cube := 16 + 36*r + 6*g + b
	cubeDist := dist(c, rgb{levels[r], levels[g], levels[b]})
	grey := (c.r + c.g + c.b) / 3
	gi := min(max((grey-8+5)/10, 0), 23)
	gv := 8 + 10*gi
	if dist(c, rgb{gv, gv, gv}) < cubeDist {
		return 232 + gi
	}
	return cube
}

func dist(a, b rgb) int {
	dr, dg, db := a.r-b.r, a.g-b.g, a.b-b.b
	return dr*dr + dg*dg + db*db
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// isTerminal reports whether w is an interactive terminal. It is a
// variable so tests can pretend.
var isTerminal = func(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// useColor follows the NO_COLOR convention (https://no-color.org) and
// leaves dumb terminals alone.
func useColor(w io.Writer) bool {
	term := os.Getenv("TERM")
	return isTerminal(w) && os.Getenv("NO_COLOR") == "" && term != "dumb" && term != ""
}
