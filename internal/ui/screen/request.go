// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package screen

import (
	"fmt"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// Request is what a person asked for and the Model cannot do itself.
type Request struct {
	Process collect.Process
	Do      string // "detail", or one of the answers of the menu
}

// answers are the keys of the menu, and what each asks for.
var answers = map[string]string{"y": "end", "f": "force", "z": "suspend", "c": "resume", "n": "slow"}

// Wanted returns what was asked for since the last call, once.
func (m *Model) Wanted() (Request, bool) {
	r := m.wanted
	m.wanted = Request{}
	return r, r.Do != ""
}

// Tell shows the outcome of a Request until the next key.
func (m *Model) Tell(text string) { m.told = clean(text) }

// ShowDetail shows lines about a process until the next key.
func (m *Model) ShowDetail(lines []string) { m.detail = lines }

// ask opens the menu for the chosen process. It stays with that process,
// whatever happens to the list meanwhile.
func (m *Model) ask() {
	if m.selected < len(m.shown) {
		m.target = m.shown[m.selected]
	}
}

// answer takes the key of an open menu: any other key closes it.
func (m *Model) answer(k string) {
	if do, ok := answers[k]; ok {
		m.wanted = Request{Process: m.target, Do: do}
	}
	m.target = collect.Process{}
}

// menu names the process it is about, in full where there is room.
func (m *Model) menu() string {
	name := fmt.Sprintf("%s %d: ", clean(m.target.Name), m.target.PID)
	const long = "y end  f force  z suspend  c resume  n slow down  esc no"
	if len([]rune(name))+len(long) <= m.width {
		return name + long
	}
	return name + "y end f force z c n esc"
}
