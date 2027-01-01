// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package screen

import "github.com/sebastienrousseau/dot-top/internal/collect"

// asTree puts each process under the one that started it, and keeps the
// order among those with the same parent.
func (m *Model) asTree() {
	here := make(map[int]bool, len(m.shown))
	for _, p := range m.shown {
		here[p.PID] = true
	}
	under := make(map[int][]collect.Process, len(m.shown))
	for _, p := range m.shown {
		parent := p.PPID
		if !here[parent] || parent == p.PID {
			parent = -1
		}
		under[parent] = append(under[parent], p)
	}
	m.shown, m.depth = m.shown[:0], m.depth[:0]
	m.branch(under, -1, 0)
	// The list is not read in one instant: two reused numbers can name each
	// other as parent. Such processes are shown at the left, not lost.
	for len(under) > 0 {
		for parent := range under {
			m.branch(under, parent, 0)
			break
		}
	}
}

// branch adds what is under parent, and takes it out of under.
func (m *Model) branch(under map[int][]collect.Process, parent, depth int) {
	children := under[parent]
	delete(under, parent)
	for _, p := range children {
		m.shown = append(m.shown, p)
		m.depth = append(m.depth, depth)
		m.branch(under, p.PID, depth+1)
	}
}

// use is what a session and all that it started take.
type use struct {
	runs bool
	cpu  float64
	rss  uint64
	ok   bool
}

// place is where a program works.
type place struct{ tool, folder string }

// Use is what an agent takes, with all that it started. Known is false where
// nobody can tell.
type Use struct {
	Agent  Agent
	CPU    float64 // percent of a core
	Memory uint64  // bytes
	Known  bool
	Runs   bool // its program runs in its folder: a tool that was killed reports no end
}

// Uses returns what each agent takes now.
func (m *Model) Uses() []Use {
	out := make([]Use, 0, len(m.agents))
	for i, a := range m.agents {
		out = append(out, Use{Agent: a, CPU: m.used[i].cpu, Memory: m.used[i].rss, Known: m.used[i].ok, Runs: m.used[i].runs})
	}
	return out
}

// Values returns the last value of each metric. It is not to be changed.
func (m *Model) Values() map[string]float64 { return m.values }

// uses finds what each agent takes. A session is known by its program and
// folder; where that fits more than one, nobody can tell, and it stays n/a.
func (m *Model) uses() []use {
	out := make([]use, len(m.agents))
	if len(m.agents) == 0 {
		return out
	}
	under := make(map[int][]*collect.Process, len(m.procs))
	for i := range m.procs {
		under[m.procs[i].PPID] = append(under[m.procs[i].PPID], &m.procs[i])
	}
	roots, sessions := m.roots(), map[place]int{}
	for _, a := range m.agents {
		sessions[place{a.Tool, a.Path}]++
	}
	for i, a := range m.agents {
		at := place{a.Tool, a.Path}
		out[i].runs = len(roots[at]) > 0
		if len(roots[at]) == 1 && sessions[at] == 1 {
			out[i].ok = true
			out[i].add(roots[at][0], under, 0)
		}
	}
	return out
}

// roots are the programs with a known place, without those that the same
// program started there: they belong to it.
func (m *Model) roots() map[place][]*collect.Process {
	at := make(map[int]place, 16)
	for i := range m.procs {
		if p := &m.procs[i]; p.Folder != "" {
			at[p.PID] = place{p.Name, p.Folder}
		}
	}
	out := map[place][]*collect.Process{}
	for i := range m.procs {
		p := &m.procs[i]
		if here, known := at[p.PID]; known && at[p.PPID] != here {
			out[here] = append(out[here], p)
		}
	}
	return out
}

// deepest bounds the walk, should numbers that were used again form a ring.
const deepest = 64

func (u *use) add(p *collect.Process, under map[int][]*collect.Process, depth int) {
	u.cpu += max(measured(p.CPU), 0)
	u.rss += p.RSS
	if depth == deepest {
		return
	}
	for _, child := range under[p.PID] {
		u.add(child, under, depth+1)
	}
}
