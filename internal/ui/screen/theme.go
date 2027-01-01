// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package screen

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// readable is the contrast that WCAG asks of text at level AAA.
const readable = 7

// Theme holds the two colours of the screen. The zero value stands for the
// terminal's own sixteen, which its theme chose to be readable.
type Theme struct{ warn, alarm style }

// ThemeFrom reads the palette that the dotfiles write for their theme
// (~/.config/dotfiles/palette.env). A colour that is missing, or too faint on
// the background of the theme, stays the terminal's.
func ThemeFrom(palette string) Theme {
	colours := map[string][3]float64{}
	for line := range strings.Lines(palette) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if c, valid := colourOf(value); ok && valid {
			colours[key] = c
		}
	}
	ground, ok := colours["BG"]
	if !ok {
		return Theme{}
	}
	pick := func(name, before string) style {
		c, ok := colours[name]
		if !ok || contrast(c, ground) < readable {
			return plain
		}
		return style(fmt.Sprintf("%s38;2;%.0f;%.0f;%.0f", before, c[0], c[1], c[2]))
	}
	return Theme{warn: pick("WARNING", ""), alarm: pick("ERROR", "1;")}
}

// of is the style to write for s.
func (t Theme) of(s style) style {
	switch {
	case s == warn && t.warn != plain:
		return t.warn
	case s == alarm && t.alarm != plain:
		return t.alarm
	}
	return s
}

// colourOf reads #rrggbb.
func colourOf(text string) (c [3]float64, ok bool) {
	if len(text) != 7 || text[0] != '#' {
		return c, false
	}
	n, err := strconv.ParseUint(text[1:], 16, 32)
	if err != nil {
		return c, false
	}
	return [3]float64{float64(n >> 16), float64(n >> 8 & 0xff), float64(n & 0xff)}, true
}

// contrast is the ratio of WCAG 2 between two colours: 1 to 21.
func contrast(a, b [3]float64) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func luminance(c [3]float64) float64 {
	sum := 0.0
	for i, weight := range [3]float64{0.2126, 0.7152, 0.0722} {
		v := c[i] / 255
		if v <= 0.04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		sum += weight * v
	}
	return sum
}
