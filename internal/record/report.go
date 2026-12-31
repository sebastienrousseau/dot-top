// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package record

import (
	"cmp"
	"path/filepath"
	"slices"
)

// Row is what one agent, or all agents in one project, did and took.
type Row struct {
	Name       string  `json:"name"`
	Running    int     `json:"running_seconds"`
	Blocked    int     `json:"blocked_seconds"` // waiting for a person
	CPU        float64 `json:"cpu_seconds"`
	PeakMemory uint64  `json:"peak_memory_bytes"`
	Measured   int     `json:"measured_seconds"` // how long CPU and memory were known
}

// Report adds records up.
type Report struct {
	by   func(Agent) string
	rows map[string]*Row
}

// Groups are what a report can be by.
var Groups = map[string]func(Agent) string{
	"agent": func(a Agent) string { return a.Tool },
	"model": func(a Agent) string {
		if a.Model == "" {
			return "n/a"
		}
		return a.Model
	},
	"project": func(a Agent) string { return filepath.Clean(a.Folder) },
}

// NewReport returns an empty report by one of the Groups.
func NewReport(by func(Agent) string) *Report { return &Report{by: by, rows: map[string]*Row{}} }

// Add counts a record. The time of two sessions that run at once counts
// twice, as their processor time does; the memory of one moment is added up.
func (r *Report) Add(rec Record) {
	memory := map[string]uint64{}
	for _, a := range rec.Agents {
		name := r.by(a)
		row := r.rows[name]
		if row == nil {
			row = &Row{Name: name}
			r.rows[name] = row
		}
		switch a.State {
		case "running":
			row.Running += rec.Seconds
		case "blocked":
			row.Blocked += rec.Seconds
		}
		if a.CPU != nil && a.Memory != nil {
			row.CPU += *a.CPU / 100 * float64(rec.Seconds)
			row.Measured += rec.Seconds
			memory[name] += *a.Memory
		}
	}
	for name, m := range memory {
		r.rows[name].PeakMemory = max(r.rows[name].PeakMemory, m)
	}
}

// Rows returns the rows, the one that ran longest first.
func (r *Report) Rows() []Row {
	out := make([]Row, 0, len(r.rows))
	for _, row := range r.rows {
		out = append(out, *row)
	}
	slices.SortFunc(out, func(a, b Row) int {
		return cmp.Or(cmp.Compare(b.Running, a.Running), cmp.Compare(b.CPU, a.CPU), cmp.Compare(a.Name, b.Name))
	})
	return out
}
