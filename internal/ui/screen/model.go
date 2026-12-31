// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

// Package screen is what dot-top shows: a Model that takes messages (Update)
// and gives lines of text (View). It reads nothing itself.
package screen

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
	"github.com/sebastienrousseau/dot-top/internal/store"
)

// Box is a part of the screen that a key shows or hides.
type Box int

// The boxes, in the order of their keys 1 to 7.
const (
	CPU Box = iota
	Memory
	Disk
	Network
	Agents
	Processes
	Hardware
	boxes
)

// Agent is a session of an AI tool, as its hook reported it last.
type Agent struct {
	Tool, State string
	Path        string // its folder in full, which finds its process
	Folder      string // the same as a person writes it, with ~
	Since       time.Time
	Cache       *Cache // nil where nobody can tell
}

// Cache is how well an agent uses its prompt cache.
type Cache struct {
	Model   string  // of the last request
	Context int     // its tokens
	Hit     float64 // percent of the last requests' tokens that were read from it
	Miss    string  // why it was last missed, or empty
	MissAt  time.Time
}

// sortKey orders the processes.
type sortKey int

const (
	byCPU sortKey = iota
	byMemory
	byName
	sortKeys
)

func (k sortKey) String() string { return [...]string{"cpu", "memory", "name"}[k] }

// history is how many readings a graph can show: a wide window's columns.
const history = 256

// Model is the state of the screen.
type Model struct {
	Colour bool // styles are allowed; states are always named in words too
	Theme  Theme

	width, height int
	hidden        [boxes]bool
	values        map[string]float64
	past          map[string]*store.Series
	missing       map[string]string // collector: why it gave nothing
	procs         []collect.Process
	shown         []collect.Process // procs, filtered and sorted
	depth         []int             // of each shown one, in the tree
	tree          bool
	target        collect.Process // the menu is about it; PID 0: no menu
	wanted        Request
	told          string
	detail        []string
	agents        []Agent
	alerts        []string
	used          []use // by each agent
	now           time.Time
	order         sortKey
	filter        string
	typing        bool
	paused        bool
	replayed      string // when it was, for a recording
	help          bool
	selected      int
	graphs        []float64 // reused by View
}

// New returns a Model with no readings yet.
func New(colour bool) *Model {
	return &Model{
		Colour: colour, values: map[string]float64{}, missing: map[string]string{},
		past: map[string]*store.Series{}, width: 80, height: 24,
	}
}

// Resize tells the Model how large the window is.
func (m *Model) Resize(width, height int) { m.width, m.height = max(width, 1), max(height, 1) }

// SetAgents replaces the list of agents.
func (m *Model) SetAgents(a []Agent) {
	if !m.paused {
		m.agents = a
		m.used = m.uses()
	}
}

// SetAlerts replaces what needs a person now.
func (m *Model) SetAlerts(a []string) {
	if !m.paused {
		m.alerts = a
	}
}

// Replay shows a moment of a recording: agents with what they took then, and
// a line that says when it was. Processes are not recorded.
func (m *Model) Replay(uses []Use, when string) {
	m.replayed, m.hidden[Processes] = when, true
	m.agents, m.used = m.agents[:0], m.used[:0]
	for _, u := range uses {
		m.agents = append(m.agents, u.Agent)
		m.used = append(m.used, use{cpu: u.CPU, rss: u.Memory, ok: u.Known, runs: u.Runs})
	}
}

// Take stores what a collector measured, or why it could not.
func (m *Model) Take(r collect.Result) {
	if m.paused {
		return
	}
	if r.Err != nil {
		m.missing[r.Collector] = r.Err.Error()
		return
	}
	delete(m.missing, r.Collector)
	m.now = r.Sample.Time
	for _, v := range r.Sample.Metrics {
		m.values[v.Name] = v.Value
	}
	for _, name := range graphed[r.Collector] {
		if v, ok := r.Sample.Value(name); ok {
			s := m.past[name]
			if s == nil {
				s = store.NewSeries(history)
				m.past[name] = s
			}
			s.Push(r.Sample.Time, v)
		}
	}
	if r.Collector == "proc" {
		m.procs = r.Sample.Processes
		m.arrange()
		m.used = m.uses()
	}
}

// graphed names the metrics of each collector that have a graph.
var graphed = map[string][]string{
	"cpu": {"cpu.total"}, "mem": {"mem.used"}, "disk": {"disk.read", "disk.write"}, "net": {"net.down", "net.up"},
}

// arrange filters and sorts the processes, and keeps the same one selected.
func (m *Model) arrange() {
	var chosen collect.Process
	if m.selected < len(m.shown) {
		chosen = m.shown[m.selected]
	}
	m.shown = m.shown[:0]
	want := strings.ToLower(m.filter)
	for _, p := range m.procs {
		if want == "" || strings.Contains(strings.ToLower(p.Name), want) {
			m.shown = append(m.shown, p)
		}
	}
	slices.SortFunc(m.shown, m.compare)
	m.depth = m.depth[:0]
	if m.tree {
		m.asTree()
	}
	m.follow(chosen)
}

// follow selects the same process again, wherever it is now. The first row
// is no choice of anybody: it stays the first.
func (m *Model) follow(chosen collect.Process) {
	i := slices.IndexFunc(m.shown, func(p collect.Process) bool { return p.PID == chosen.PID && p.Start == chosen.Start })
	if i < 0 || m.selected == 0 {
		i = min(m.selected, max(len(m.shown)-1, 0))
	}
	m.selected = i
}

func (m *Model) compare(a, b collect.Process) int {
	c := 0
	switch m.order {
	case byCPU:
		c = cmp.Compare(measured(b.CPU), measured(a.CPU))
	case byMemory:
		c = cmp.Compare(b.RSS, a.RSS)
	case byName:
		c = cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	}
	return cmp.Or(c, cmp.Compare(b.RSS, a.RSS), cmp.Compare(a.PID, b.PID))
}

// measured puts what has no value yet behind everything that has.
func measured(v float64) float64 {
	if math.IsNaN(v) {
		return -1
	}
	return v
}

// Key is one key: a letter, or a name such as "up", "enter" and "esc".
// It returns false when dot-top is to end.
func (m *Model) Key(k string) bool {
	if k == "ctrl+c" {
		return false
	}
	m.told, m.detail = "", nil
	switch {
	case m.typing:
		m.typed(k)
		return true
	case m.target.PID != 0:
		m.answer(k)
		return true
	}
	if len(k) == 1 && k[0] >= '1' && k[0] < '1'+byte(boxes) {
		m.hidden[k[0]-'1'] = !m.hidden[k[0]-'1']
		return true
	}
	if !m.look(k) {
		m.command(k)
	}
	return k != "q"
}

// look changes what is shown; false: k is no key for that.
func (m *Model) look(k string) bool {
	switch k {
	case "a":
		m.OnlyAgents(!m.onlyAgents())
	case "t":
		m.tree = !m.tree
		m.arrange()
	default:
		return false
	}
	return true
}

// command does what a key stands for while no name is typed.
func (m *Model) command(k string) {
	switch k {
	case "esc":
		m.help, m.filter = false, ""
		m.arrange()
	case "?", "h":
		m.help = !m.help
	case "/":
		m.typing = true
	case "s":
		m.order = (m.order + 1) % sortKeys
		m.selected = 0
		m.arrange()
	case "x":
		m.ask()
	case "enter":
		if m.selected < len(m.shown) {
			m.wanted = Request{Process: m.shown[m.selected], Do: "detail"}
		}
	case "space", "p":
		m.paused = !m.paused
	default:
		m.move(k)
	}
}

// OnlyAgents hides everything but the agents, or shows everything.
func (m *Model) OnlyAgents(only bool) {
	for b := range boxes {
		m.hidden[b] = only && b != Agents
	}
}

func (m *Model) onlyAgents() bool {
	for b := range boxes {
		if m.hidden[b] != (b != Agents) {
			return false
		}
	}
	return true
}

// typed edits the filter.
func (m *Model) typed(k string) {
	switch {
	case k == "enter":
		m.typing = false
	case k == "esc":
		m.typing, m.filter = false, ""
	case k == "backspace":
		if r := []rune(m.filter); len(r) > 0 {
			m.filter = string(r[:len(r)-1])
		}
	case k == "space":
		m.filter += " "
	case len([]rune(k)) == 1:
		m.filter += k
	}
	m.selected = 0
	m.arrange()
}

// move changes the selected process.
func (m *Model) move(k string) {
	step := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1, "pgup": -10, "pgdown": 10, "home": -len(m.shown), "end": len(m.shown)}[k]
	m.selected = min(max(m.selected+step, 0), max(len(m.shown)-1, 0))
}
