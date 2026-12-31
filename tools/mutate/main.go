// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

// Command mutate plants one small fault after the other in the packages it is
// given and runs their tests. A fault that no test notices has survived: what
// that line does is not protected. No file of the repository is changed; go
// test reads the faulty copy through -overlay.
//
//	go run ./tools/mutate -min 80 ./internal/control
//
// A line that ends in "// mutate: ignore, REASON" is left alone.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// mutant is a fault: at a place in a file, one text in place of another.
type mutant struct {
	pkg, file, was, is string
	line, from         int
}

func (m mutant) String() string { return fmt.Sprintf("%s:%d: %s -> %s", m.file, m.line, m.was, m.is) }

// swaps are the operators and what each becomes.
var swaps = map[token.Token]token.Token{
	token.EQL: token.NEQ, token.NEQ: token.EQL, token.LSS: token.LEQ, token.LEQ: token.LSS,
	token.GTR: token.GEQ, token.GEQ: token.GTR, token.LAND: token.LOR, token.LOR: token.LAND,
	token.ADD: token.SUB, token.SUB: token.ADD, token.MUL: token.QUO, token.QUO: token.MUL,
}

func main() {
	least := flag.Int("min", 80, "fail under this percentage of noticed faults")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: mutate [-min N] PACKAGE-FOLDER...")
		os.Exit(64)
	}
	if err := run(*least, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "mutate:", err)
		os.Exit(1)
	}
}

func run(least int, folders []string) error {
	var failed error
	for _, f := range folders {
		failed = errors.Join(failed, score(least, f))
	}
	return failed
}

// score tries the faults of one package.
func score(least int, folder string) error {
	all, err := mutants(folder)
	if err != nil {
		return err
	}
	if out, ok := passes(folder, ""); !ok {
		return fmt.Errorf("the tests of %s fail without a fault:\n%s", folder, out)
	}
	count := map[fate]int{}
	for i, f := range fates(all) {
		if count[f]++; f == survived {
			fmt.Println("survived:", all[i])
		}
	}
	tried := count[noticed] + count[survived]
	if tried == 0 {
		return fmt.Errorf("%s: there is nothing to change", folder)
	}
	percent := 100 * count[noticed] / tried
	fmt.Printf("%s: %d of %d faults noticed, %d%%; %d more are no Go\n", folder, count[noticed], tried, percent, count[invalid])
	if percent < least {
		return fmt.Errorf("%s: at least %d%% are wanted", folder, least)
	}
	return nil
}

// fate is what became of a fault.
type fate int

const (
	survived fate = iota
	noticed
	invalid // the compiler refused it: that says nothing about the tests
)

// fates tries each fault, a few at once.
func fates(all []mutant) []fate {
	out := make([]fate, len(all))
	var wait sync.WaitGroup
	slots := make(chan struct{}, max(runtime.NumCPU()/4, 2))
	for i, m := range all {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			out[i] = m.try()
		})
	}
	wait.Wait()
	return out
}

// mutants lists the faults for the files of this system in a folder.
func mutants(folder string) ([]mutant, error) {
	p, err := build.ImportDir(folder, 0)
	if err != nil {
		return nil, err
	}
	var out []mutant
	for _, name := range p.GoFiles {
		file := filepath.Join(folder, name)
		text, err := os.ReadFile(file) // #nosec G304 -- a source file of the package it was given
		if err != nil {
			return nil, err
		}
		found, err := faults(file, text)
		if err != nil {
			return nil, err
		}
		for _, m := range found {
			m.pkg = folder
			out = append(out, m)
		}
	}
	return out, nil
}

// faults lists what can be changed in a file.
func faults(file string, text []byte) ([]mutant, error) {
	set := token.NewFileSet()
	tree, err := parser.ParseFile(set, file, text, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	lines := bytes.Split(text, []byte("\n"))
	var out []mutant
	add := func(at token.Pos, was, is string) {
		p := set.Position(at)
		if !bytes.Contains(lines[p.Line-1], []byte("// mutate: ignore, ")) {
			out = append(out, mutant{file: file, line: p.Line, from: p.Offset, was: was, is: is})
		}
	}
	ast.Inspect(tree, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BinaryExpr:
			if is, ok := swaps[n.Op]; ok && !hasText(n) {
				add(n.OpPos, n.Op.String(), is.String())
			}
		case *ast.UnaryExpr:
			if n.Op == token.NOT {
				add(n.OpPos, "!", "")
			}
		case *ast.ExprStmt:
			from, to := set.Position(n.Pos()).Offset, set.Position(n.End()).Offset
			add(n.Pos(), string(text[from:to]), "")
		}
		return true
	})
	return out, nil
}

// hasText is true for texts that are joined: they cannot be subtracted.
func hasText(n *ast.BinaryExpr) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		l, ok := n.(*ast.BasicLit)
		found = found || (ok && l.Kind == token.STRING)
		return !found
	})
	return found && n.Op == token.ADD
}

// try runs the tests against the fault.
func (m mutant) try() fate {
	folder, err := os.MkdirTemp("", "mutate")
	if err != nil {
		return survived
	}
	defer func() { _ = os.RemoveAll(folder) }()
	overlay, err := m.plant(folder)
	if err != nil {
		return survived
	}
	switch out, ok := passes(m.pkg, overlay); {
	case ok:
		return survived
	case strings.Contains(out, "[build failed]"):
		return invalid
	}
	return noticed
}

// plant writes the faulty copy, and the file that puts it in the place of the
// real one.
func (m mutant) plant(folder string) (overlay string, err error) {
	text, err := os.ReadFile(m.file)
	if err != nil {
		return "", err
	}
	file, err := filepath.Abs(m.file)
	if err != nil {
		return "", err
	}
	copied, overlay := filepath.Join(folder, "faulty.go"), filepath.Join(folder, "overlay.json")
	list, err := json.Marshal(map[string]map[string]string{"Replace": {file: copied}})
	if err != nil {
		return "", err
	}
	faulty := string(text[:m.from]) + m.is + string(text[m.from+len(m.was):])
	err = errors.Join(os.WriteFile(copied, []byte(faulty), 0o600), os.WriteFile(overlay, list, 0o600)) // #nosec G703 -- in a new folder of this program
	return overlay, err
}

// passes runs the tests of a package. One that hangs has noticed.
func passes(folder, overlay string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, "go", "test", "-count=1", "-timeout=60s", "-overlay="+overlay, "./"+strings.TrimPrefix(filepath.ToSlash(folder), "./")) // #nosec G204 -- a developer's own arguments
	c.WaitDelay = time.Second
	out, err := c.CombinedOutput()
	return string(out), err == nil
}
