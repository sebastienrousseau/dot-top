// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package screen

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sebastienrousseau/dot-top/internal/collect"
	"github.com/sebastienrousseau/dot-top/internal/ui/graph"
)

// wide is the width from which the processes stand beside the rest.
const wide = 110

// View returns the lines of the screen, at most as many as the window has,
// each no wider than it.
func (m *Model) View() []string {
	if m.help || len(m.detail) > 0 {
		return m.page()
	}
	alert := m.alertLine()
	body := m.height - 1 - len(alert)
	var lines []string
	if m.width >= wide && !m.hidden[Processes] && !m.onlyProcesses() {
		left := m.width * 2 / 5
		lines = beside(m.status(left, body), m.table(m.width-left-2, body), left, body)
	} else {
		lines = m.status(m.width, body)
		if rest := body - len(lines); rest > 2 && !m.hidden[Processes] {
			lines = append(lines, m.table(m.width, rest)...)
		}
	}
	lines = lines[:min(len(lines), body)]
	for len(lines) < body {
		lines = append(lines, "")
	}
	return m.fitted(append(append(alert, lines...), m.footer()))
}

// alertLine is the first line while something needs a person: what, and how
// many more there are. A window of three lines has no room for it.
func (m *Model) alertLine() []string {
	if len(m.alerts) == 0 || m.height < 4 {
		return nil
	}
	more := ""
	if n := len(m.alerts) - 1; n > 0 {
		more = fmt.Sprintf(" +%d", n)
	}
	text := fit("! "+clean(m.alerts[0]), max(m.width-len(more), 0))
	return []string{m.paint(alarm, fit(text+more, m.width))}
}

// page is the help or the detail, alone on the screen.
func (m *Model) page() []string {
	lines := m.detail
	if m.help {
		lines = helpText[:]
	}
	out := make([]string, m.height)
	for i := range min(len(lines), m.height) {
		out[i] = fit(clean(lines[i]), m.width)
	}
	return out
}

func (m *Model) onlyProcesses() bool {
	for b := range boxes {
		if b != Processes && !m.hidden[b] {
			return false
		}
	}
	return true
}

func (m *Model) fitted(lines []string) []string { return lines[:min(len(lines), m.height)] }

// beside joins two columns.
func beside(left, right []string, width, height int) []string {
	out := make([]string, 0, height)
	for i := range height {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out = append(out, l+strings.Repeat(" ", max(width-visible(l), 0))+"  "+r)
	}
	return out
}

// status is everything but the processes.
func (m *Model) status(width, height int) []string {
	var out []string
	if !m.hidden[CPU] {
		rows := 1
		if height >= 24 {
			rows = 3
		}
		out = append(out, m.gauge(width, rows, "cpu", "cpu.total", percent, 100)...)
	}
	if !m.hidden[Memory] {
		out = append(out, m.gauge(width, 1, "mem", "mem.used", bytesOf, m.values["mem.total"])...)
	}
	if !m.hidden[Disk] {
		out = append(out, m.pair(width, "disk", "read ", "disk.read", "write", "disk.write")...)
	}
	if !m.hidden[Network] {
		out = append(out, m.pair(width, "net", "down ", "net.down", "up   ", "net.up")...)
	}
	if !m.hidden[Hardware] {
		out = append(out, m.hardware(width)...)
	}
	if m.onlyAgents() {
		return m.agentPage(width, height)
	}
	if !m.hidden[Agents] && len(m.agents) > 0 {
		out = append(out, m.agentLines(width, max(height/4, 2))...)
	}
	return out
}

// gauge is a name, a value and its graph, against the most it can be.
func (m *Model) gauge(width, rows int, box, metric string, format func(float64) string, most float64) []string {
	v, ok := m.values[metric]
	if !ok {
		return []string{m.none(width, box)}
	}
	head := fmt.Sprintf("%-5s%6s ", box, format(v))
	return m.drawn(width, rows, head, metric, most, level(v, most))
}

// pair is two rates, each with a graph against the most of its own past.
func (m *Model) pair(width int, box, nameA, a, nameB, b string) []string {
	var out []string
	for i, metric := range []string{a, b} {
		v, ok := m.values[metric]
		if !ok {
			return []string{m.none(width, box)}
		}
		most := 1.0
		m.graphs = m.past[metric].Values(m.graphs)
		for _, p := range m.graphs {
			most = max(most, p)
		}
		label := []string{nameA, nameB}[i]
		out = append(out, m.drawn(width, 1, fmt.Sprintf("%s%6s ", label, bytesOf(v)), metric, most, plain)...)
	}
	return out
}

// drawn puts the graph of a metric behind head.
func (m *Model) drawn(width, rows int, head, metric string, most float64, s style) []string {
	cells := width - len(head)
	if cells < 1 || most <= 0 {
		return []string{fit(head, width)}
	}
	g, err := graph.New(cells, rows, graph.Braille)
	if err != nil {
		return []string{fit(head, width)}
	}
	m.graphs = m.past[metric].Values(m.graphs)
	scaled := m.graphs
	for i := range scaled {
		scaled[i] = 100 * scaled[i] / most
	}
	g.Fill(scaled)
	out := strings.Split(g.String(), "\n")
	for i := range out {
		lead := strings.Repeat(" ", len(head))
		if i == 0 {
			lead = m.paint(bold, head)
		}
		out[i] = lead + m.paint(s, out[i])
	}
	return out
}

// none says that a box has no value, and why when it is known.
func (m *Model) none(width int, box string) string {
	why := "n/a, first reading"
	if reason, ok := m.missing[box]; ok {
		why = "n/a: " + reason
	}
	return fit(fmt.Sprintf("%-5s%s", box, clean(why)), width)
}

// agentLines lists the agents: those that wait for a person first.
func (m *Model) agentLines(width, most int) []string {
	out := []string{m.paint(bold, fit(fmt.Sprintf("agents %d", len(m.agents)), width))}
	for i := range m.agents {
		if i == most {
			return append(out, fit(fmt.Sprintf("  and %d more", len(m.agents)-most), width))
		}
		out = append(out, m.agentLine(i, width))
	}
	return out
}

func (m *Model) agentLine(i, width int) string {
	a := m.agents[i]
	s := plain
	if a.State == "blocked" || a.State == "error" {
		s = alarm
	}
	row := fit(fmt.Sprintf("%-8s", clean(a.State)), width)
	rest := fmt.Sprintf(" %-9s", clean(a.Tool))
	if width >= 60 {
		rest = m.usage(i) + rest
	}
	if !m.now.IsZero() && width >= 50 {
		since := ""
		if !a.Since.IsZero() {
			since = age(m.now.Sub(a.Since))
		}
		rest = fmt.Sprintf(" %4s%s", since, rest)
	}
	rest += tail(clean(a.Folder), width-len(row)-len([]rune(rest)))
	return m.paint(s, row) + fit(rest, width-len(row))
}

// agentPage shows the agents alone, each with its prompt cache under it.
func (m *Model) agentPage(width, height int) []string {
	out := []string{m.paint(bold, fit(fmt.Sprintf("agents %d", len(m.agents)), width))}
	for i := range m.agents {
		if len(out)+2 > height {
			break
		}
		out = append(out, m.agentLine(i, width), m.cacheLine(m.agents[i].Cache, width))
	}
	return out
}

func (m *Model) cacheLine(c *Cache, width int) string {
	if c == nil {
		return fit("  tokens n/a", width)
	}
	text, s := fmt.Sprintf("  %s tokens, %.0f%% cached", count(c.Context), c.Hit), plain
	if c.Miss != "" {
		format := ", missed %[2]s: %[1]s"
		if width < 60 {
			format = ", %s %s"
		}
		text += fmt.Sprintf(format, clean(c.Miss), ago(m.now.Sub(c.MissAt)))
	}
	if c.Hit < 50 {
		s = warn
	}
	return m.paint(s, fit(text, width))
}

// usage is what an agent and all that it started take.
func (m *Model) usage(agent int) string {
	if agent >= len(m.used) || !m.used[agent].ok {
		return fmt.Sprintf(" %5s %6s", "n/a", "n/a")
	}
	return fmt.Sprintf(" %5.1f %6s", m.used[agent].cpu, bytesOf(float64(m.used[agent].rss)))
}

// table is the list of processes, scrolled to the selected one.
func (m *Model) table(width, height int) []string {
	title := fmt.Sprintf("processes %d by %s", len(m.shown), m.order)
	if m.filter != "" || m.typing {
		title += "  /" + clean(m.filter)
	}
	out := []string{m.paint(bold, fit(title, width))}
	if reason, ok := m.missing["proc"]; ok {
		return append(out, fit("n/a: "+clean(reason), width))
	}
	rows := height - 1
	first := max(m.selected-rows+1, 0)
	for i := first; i < len(m.shown) && i < first+rows; i++ {
		indent := 0
		if i < len(m.depth) {
			indent = min(m.depth[i], width/8)
		}
		line := fit(row(m.shown[i], width, indent), width)
		if i == m.selected && (m.selected > 0 || m.target.PID != 0) {
			line = m.paint(reverse, line)
		}
		out = append(out, line)
	}
	return out
}

// row is one process; a narrow window leaves the PID and the state out.
func row(p collect.Process, width, indent int) string {
	name := strings.Repeat("  ", indent) + clean(p.Name)
	cpu, memory := "n/a", "n/a"
	if !math.IsNaN(p.CPU) && !p.Closed {
		cpu = strconv.FormatFloat(p.CPU, 'f', 1, 64)
	}
	if !p.Closed {
		memory = bytesOf(float64(p.RSS))
	}
	if width < 40 {
		return fmt.Sprintf("%5s %6s %s", cpu, memory, name)
	}
	return fmt.Sprintf("%5s %6s %7d %c %s", cpu, memory, p.PID, p.State, name)
}

func (m *Model) footer() string {
	text := "q quit  / find  s sort  ? keys"
	switch {
	case m.replayed != "":
		text = m.replayed
	case m.target.PID != 0:
		text = m.menu()
	case m.told != "":
		text = m.told
	case m.typing:
		text = "type a name  enter keep  esc clear"
	case m.paused:
		text = "PAUSED  space go on  q quit"
	case m.width >= 70:
		text = "q quit  / find  s sort  t tree  x end  a agents  ? keys"
	}
	return fit(text, m.width)
}

var helpText = [...]string{
	"q  ctrl+c     quit", "up down  j k  select a process", "pgup pgdown   ten at once", "/             find by name",
	"s             sort: cpu, memory, name", "t             tree", "enter         more about it",
	"x             end, suspend, slow down", "space         pause", "1 cpu  2 mem  3 disk  4 net", "5 agents  6 processes  7 sensors", "a             only the agents, with their prompt cache",
	"esc           clear, close",
}

// style is how a text looks. Colours are the terminal's own sixteen, unless
// a Theme has its own.
type style string

const (
	plain   style = ""
	bold    style = "1"
	reverse style = "7"
	warn    style = "33"
	alarm   style = "1;31"
)

func (m *Model) paint(s style, text string) string {
	if s == plain || !m.Colour {
		return text
	}
	return "\x1b[" + string(m.Theme.of(s)) + "m" + text + "\x1b[0m"
}

func level(v, most float64) style {
	switch {
	case most > 0 && v >= 0.9*most:
		return alarm
	case most > 0 && v >= 0.7*most:
		return warn
	}
	return plain
}

func percent(v float64) string { return strconv.FormatFloat(v, 'f', 0, 64) + "%" }

// bytesOf writes an amount in at most five characters: 0, 812K, 3.4G.
func bytesOf(v float64) string {
	units := " KMGTP"
	i := 0
	for v >= 1000 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i > 0 && v < 9.95 {
		return strconv.FormatFloat(v, 'f', 1, 64) + units[i:i+1]
	}
	return strings.TrimSpace(strconv.FormatFloat(v, 'f', 0, 64) + units[i:i+1])
}

// count writes a number of tokens: 812, 142K, 1.2M.
func count(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 999500:
		return strconv.Itoa((n+500)/1000) + "K"
	}
	return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
}

func ago(d time.Duration) string {
	if d < time.Minute {
		return "now"
	}
	return age(d) + " ago"
}

func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	}
	return strconv.Itoa(int(d.Hours()/24)) + "d"
}

// Clean makes a text of another program safe to show.
func Clean(s string) string { return clean(s) }

// clean makes a text of another program safe to show: no control character
// reaches the terminal, and each character is one column wide.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 0x1100 || !unicode.IsPrint(r) || unicode.Is(unicode.Mn, r) {
			return '?'
		}
		return r
	}, s)
}

// fit cuts a text without styles to a width.
func fit(s string, width int) string {
	r := []rune(s)
	if len(r) <= max(width, 0) {
		return s
	}
	return string(r[:max(width, 0)])
}

// tail cuts a folder at its start: its end tells it from the others.
func tail(s string, width int) string {
	r := []rune(s)
	if len(r) <= width || width < 2 {
		return s
	}
	r = r[len(r)-width+1:]
	if i := slices.Index(r, '/'); i > 0 {
		r = r[i:]
	}
	return "…" + string(r)
}

// visible is the width of a text with styles.
func visible(s string) int {
	n, inside := 0, false
	for _, r := range s {
		switch {
		case r == '\x1b':
			inside = true
		case inside:
			inside = r != 'm'
		default:
			n++
		}
	}
	return n
}
