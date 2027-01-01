// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const source = `package sample

func Less(a, b int) bool { return a < b }

func Not(a bool) bool { return !a }

func Same(a, b int) bool { return a == b } // mutate: ignore, a reason

func Name(a string) string { return a + ".go" }
`

func TestFaults(t *testing.T) {
	found, err := faults("sample.go", []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(found))
	for _, m := range found {
		got = append(got, m.String())
	}
	if want := "sample.go:3: < -> <=|sample.go:5: ! -> "; strings.Join(got, "|") != want {
		t.Errorf("got %q", got)
	}
}

// The whole way, in a module of its own: one fault is noticed, one survives.
func TestScore(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test")
	}
	t.Chdir(t.TempDir())
	for name, text := range map[string]string{
		"go.mod":                "module sample\n\ngo 1.24\n",
		"sample/sample.go":      source,
		"sample/sample_test.go": "package sample\n\nimport \"testing\"\n\nfunc TestLess(t *testing.T) {\n\tif Less(1, 1) {\n\t\tt.Error()\n\t}\n}\n",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(50, []string{"sample"}); err != nil {
		t.Errorf("half of them are noticed: %v", err)
	}
	if err := run(51, []string{"sample"}); err == nil {
		t.Error("half of them are not enough")
	}
	if b, err := os.ReadFile("sample/sample.go"); err != nil || string(b) != source {
		t.Errorf("the file was changed: %v", err)
	}
}
