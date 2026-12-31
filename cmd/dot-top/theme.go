// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"os"
	"path/filepath"

	"github.com/sebastienrousseau/dot-top/internal/ui/screen"
)

// newScreen is an empty screen in the colours of this terminal.
func newScreen() *screen.Model {
	m := screen.New(os.Getenv("NO_COLOR") == "")
	m.Theme = theme(os.Getenv)
	return m
}

// theme is that of the dotfiles where the terminal shows all colours. Over
// ssh it is not: the palette here is of another screen than the one you see.
func theme(getenv func(string) string) screen.Theme {
	if c := getenv("COLORTERM"); (c != "truecolor" && c != "24bit") || getenv("SSH_CONNECTION") != "" {
		return screen.Theme{}
	}
	folder := getenv("XDG_CONFIG_HOME")
	if folder == "" {
		folder = filepath.Join(getenv("HOME"), ".config")
	}
	b, err := os.ReadFile(filepath.Join(folder, "dotfiles", "palette.env")) // #nosec G304 G703 -- your own settings
	if err != nil {
		return screen.Theme{}
	}
	return screen.ThemeFrom(string(b))
}
