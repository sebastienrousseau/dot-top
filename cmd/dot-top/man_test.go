// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// found is every match of the pattern's group in a text, once.
func found(pattern, text string) []string {
	all := map[string]bool{}
	for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(text, -1) {
		all[m[1]] = true
	}
	return slices.Sorted(maps.Keys(all))
}

// section is the part of the page below a heading.
func section(t *testing.T, page, name string) string {
	t.Helper()
	_, after, ok := strings.Cut(page, "\n.SH "+name+"\n")
	if !ok {
		t.Fatalf("the page has no %s", name)
	}
	before, _, _ := strings.Cut(after, "\n.SH ")
	return before
}

// The page is written by hand, because dot-top reads its own arguments: what
// it names is what --help names, and the other way round.
func TestTheManualPageNamesWhatHelpNames(t *testing.T) {
	raw, err := os.ReadFile("../../man/dot-top.1")
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ReplaceAll(string(raw), `\-`, "-")
	_, commands, _ := strings.Cut(usage, "Commands:\n")
	commands, options, _ := strings.Cut(commands, "Options:\n")
	heads := strings.Join(found(`(?m)^\.TP\n(.*)$`, section(t, page, "OPTIONS")), "\n")
	for what, pair := range map[string][2][]string{
		"commands": {found(`(?m)^  (\w+(?: \w+)?)  `, commands), found(`(?m)^\.TP\n\.B (.*)$`, section(t, page, "COMMANDS"))},
		"options":  {found(`(?m)^ {2,6}(?:-\w, )?(--\w+)`, options), found(`(--\w+)`, heads)},
		"letters":  {found(`(?m)^  (-\w), `, options), found(`(?m)^\.BR (-\w) `, heads)},
	} {
		if len(pair[0]) == 0 || !slices.Equal(pair[0], pair[1]) {
			t.Errorf("%s: --help has %q, the page has %q", what, pair[0], pair[1])
		}
	}
	for _, name := range []string{"NAME", "SYNOPSIS", "DESCRIPTION", "EXIT STATUS", "ENVIRONMENT", "FILES", "EXAMPLES", "REPORTING BUGS", "SEE ALSO"} {
		section(t, page, name)
	}
}

// The manifest names the commands that dot offers as dot top: each is one of
// the program, with its options, and so is each command with an object.
func TestTheManifestOffersWhatTheProgramHas(t *testing.T) {
	raw, err := os.ReadFile("../../dot-plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	_, commands, _ := strings.Cut(usage, "Commands:\n")
	commands, options, _ := strings.Cut(commands, "Options:\n")
	pairs := strings.ReplaceAll(string(raw), "\"\nverb = \"", " ")
	offered := found(`(?m)^object = "(\w+ \w+)"$`, pairs)
	if want := found(`(?m)^  (\w+ \w+)  `, commands); !slices.Equal(offered, want) {
		t.Errorf("the manifest offers %q, the program has %q", offered, want)
	}
	for _, long := range found(`(?m)^long = "(\w+)"$`, string(raw)) {
		if !strings.Contains(options, "--"+long+" ") {
			t.Errorf("the program has no --%s", long)
		}
	}
}
