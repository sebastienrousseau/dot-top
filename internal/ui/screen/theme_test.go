// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package screen

import (
	"math"
	"testing"
)

func TestTheThemeOfTheDotfiles(t *testing.T) {
	const dark, light = "BG=#1b1c25\n", "BG=#ffffff\n"
	for palette, wanted := range map[string]Theme{
		"# palette.v1\nMODE=dark\nERROR=#ff8ac4\nWARNING=#ff9230\n" + dark: {warn: "38;2;255;146;48", alarm: "1;38;2;255;138;196"},
		"WARNING=#ff9230\r\n" + dark:                                       {warn: "38;2;255;146;48"},
		"WARNING=#ff9230\nERROR=#8b0000\n" + light:                         {alarm: "1;38;2;139;0;0"}, // orange is too faint on white
		"WARNING=#ff9230\nERROR=#ff8ac4\n":                                 {},
		"WARNING=ff9230\nERROR=#ff8acg\n" + dark:                           {},
		"WARNING=#ff9230;1\nERROR=\x1b[2J\n" + dark:                        {},
		"WARNING=#+f9230\nERROR=#ff8ac\n#ff\n" + dark:                      {},
		"": {},
	} {
		if got := ThemeFrom(palette); got != wanted {
			t.Errorf("%q: %q", palette, got)
		}
	}
}

func TestContrastIsThatOfWCAG(t *testing.T) {
	black, white, grey := [3]float64{}, [3]float64{255, 255, 255}, [3]float64{118, 118, 118}
	for wanted, pair := range map[float64][2][3]float64{21: {black, white}, 4.54: {white, grey}, 1: {grey, grey}} {
		if got := contrast(pair[0], pair[1]); math.Abs(got-wanted) > 0.005 {
			t.Errorf("%v: %v", pair, got)
		}
	}
}

func TestAThemePaintsWarningsAndAlarms(t *testing.T) {
	m := New(true)
	m.Theme = Theme{warn: "38;2;1;2;3", alarm: "1;38;2;4;5;6"}
	for s, wanted := range map[style]string{
		warn: "\x1b[38;2;1;2;3mx\x1b[0m", alarm: "\x1b[1;38;2;4;5;6mx\x1b[0m", bold: "\x1b[1mx\x1b[0m", plain: "x",
	} {
		if got := m.paint(s, "x"); got != wanted {
			t.Errorf("%q: %q", s, got)
		}
	}
	if got := New(true).paint(alarm, "x"); got != "\x1b[1;31mx\x1b[0m" {
		t.Errorf("without a theme: %q", got)
	}
	if m.Colour = false; m.paint(warn, "x") != "x" {
		t.Error("colour for one who wants none")
	}
}
