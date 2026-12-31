// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sebastienrousseau/dot-top/internal/ui/screen"
)

func TestTheThemeIsUsedWhereItIsSeen(t *testing.T) {
	const palette = "BG=#000000\nWARNING=#ffffff\n"
	home := t.TempDir()
	for _, folder := range []string{home + "/.config/dotfiles", home + "/xdg/dotfiles"} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "palette.env"), []byte(palette), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	none, themed := screen.Theme{}, screen.ThemeFrom(palette)
	for name, c := range map[string]struct {
		env    map[string]string
		wanted screen.Theme
	}{
		"full colour":    {map[string]string{"HOME": home, "COLORTERM": "truecolor"}, themed},
		"24bit":          {map[string]string{"HOME": home, "COLORTERM": "24bit"}, themed},
		"XDG":            {map[string]string{"HOME": "/none", "XDG_CONFIG_HOME": home + "/xdg", "COLORTERM": "truecolor"}, themed},
		"sixteen":        {map[string]string{"HOME": home}, none},
		"ssh":            {map[string]string{"HOME": home, "COLORTERM": "truecolor", "SSH_CONNECTION": "a 1 b 2"}, none},
		"without a file": {map[string]string{"HOME": "/none", "COLORTERM": "truecolor"}, none},
	} {
		if got := theme(func(k string) string { return c.env[k] }); got != c.wanted {
			t.Errorf("%s: %q", name, got)
		}
	}
}
