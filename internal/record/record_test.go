// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package record

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func some(r *rand.Rand, n int) []Record {
	out := make([]Record, n)
	for i := range out {
		cpu, memory := float64(r.IntN(1000))/10, r.Uint64N(1<<40)
		out[i] = Record{Time: 1798700000 + int64(i)*10, Seconds: 10, Metrics: map[string]float64{"cpu.total": r.Float64() * 100},
			Agents: []Agent{{Tool: "claude", Folder: "/w/é\n", State: "running", CPU: &cpu, Memory: &memory}, {Tool: "codex", State: "idle"}}}
	}
	return out
}

func decoded(b []byte) (out []Record, lost int) {
	lost = Decode(b, func(r Record) { out = append(out, r) })
	return out, lost
}

func framed(t *testing.T, records []Record) []byte {
	t.Helper()
	b, err := Frame(records)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestWhatGoesInComesOut(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		file, all := make([]byte, 0, 1024), make([]Record, 0, 32)
		for range r.IntN(4) {
			records := some(r, r.IntN(8))
			all = append(all, records...)
			file = append(file, framed(t, records)...)
		}
		if got, lost := decoded(file); lost != 0 || len(got) != len(all) || len(all) > 0 && !reflect.DeepEqual(got, all) {
			t.Fatalf("%d bytes lost, %d records of %d", lost, len(got), len(all))
		}
	}
}

// Whatever byte is wrong, only the frame it is in is lost.
func TestDamageCostsOneFrame(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	a, b, c := some(r, 6), some(r, 6), some(r, 6)
	first, second, third := framed(t, a), framed(t, b), framed(t, c)
	file := slices.Concat(first, second, third)
	want := slices.Concat(a, c)
	for i := range second {
		broken := slices.Clone(file)
		broken[len(first)+i] ^= 0x40
		if got, lost := decoded(broken); lost != len(second) || !reflect.DeepEqual(got, want) {
			t.Fatalf("byte %d: %d bytes lost, %d records", i, lost, len(got))
		}
	}
	for cut := range third {
		if got, lost := decoded(file[:len(first)+len(second)+cut]); lost != cut || len(got) != 12 {
			t.Fatalf("cut after %d bytes: %d lost, %d records", cut, lost, len(got))
		}
	}
}

func FuzzDecode(f *testing.F) {
	b, err := Frame(some(rand.New(rand.NewPCG(5, 6)), 3))
	if err != nil {
		f.Fatal(err)
	}
	f.Add(b)
	f.Add([]byte(strings.Repeat(mark, 5)))
	f.Fuzz(func(t *testing.T, b []byte) {
		if _, lost := decoded(b); lost < 0 || lost > len(b) {
			t.Errorf("%d of %d bytes lost", lost, len(b))
		}
	})
}

func TestADayIsSmall(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	size := 0
	for range 60 {
		size += len(framed(t, some(r, batch)))
	}
	if perDay := size * 24; perDay > 30<<20 {
		t.Errorf("%d bytes in a day", perDay)
	}
}

func TestRecorderKeepsItsDays(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "top")
	r := &Recorder{Folder: folder, Keep: 2}
	if err := r.Open(); err != nil {
		t.Fatal(err)
	}
	if err := (&Recorder{Folder: folder}).Open(); !errors.Is(err, ErrBusy) {
		t.Errorf("a second recorder: %v", err)
	}
	mine := filepath.Join(folder, "notes.dtr")
	if err := os.WriteFile(mine, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)
	fourDays(t, r, start)
	if days, err := Days(folder); err != nil || !slices.Equal(days, []string{"2027-01-01", "2027-01-02"}) {
		t.Errorf("days %v %v", days, err)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("a file of somebody else was deleted")
	}
	checkRead(t, folder, start.AddDate(0, 0, 3), 1, 7)
	checkRead(t, folder, start.AddDate(0, 0, 3), 7, 14)
}

func checkRead(t *testing.T, folder string, now time.Time, days, want int) {
	t.Helper()
	n := 0
	if lost, err := Read(folder, now, days, func(Record) { n++ }); lost != 0 || err != nil || n != want {
		t.Errorf("%d days: %d records, want %d (%d lost, %v)", days, n, want, lost, err)
	}
}

// fourDays records seven times on each of four days: more than a frame.
func fourDays(t *testing.T, r *Recorder, start time.Time) {
	t.Helper()
	for i := range 28 {
		if err := r.Add(Record{Time: start.AddDate(0, 0, i/7).Unix() + int64(i%7), Seconds: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestReport(t *testing.T) {
	cpu, memory := 50.0, uint64(100)
	rec := Record{Seconds: 10, Agents: []Agent{
		{Tool: "claude", Model: "opus", Folder: "/a", State: "running", CPU: &cpu, Memory: &memory},
		{Tool: "claude", Folder: "/b/", State: "blocked", CPU: &cpu, Memory: &memory},
		{Tool: "codex", Folder: "/b", State: "running"},
	}}
	for by, want := range map[string][]Row{
		"agent":   {{Name: "claude", Running: 20, Blocked: 20, CPU: 20, PeakMemory: 200, Measured: 40}, {Name: "codex", Running: 20}},
		"model":   {{Name: "n/a", Running: 20, Blocked: 20, CPU: 10, PeakMemory: 100, Measured: 20}, {Name: "opus", Running: 20, CPU: 10, PeakMemory: 100, Measured: 20}},
		"project": {{Name: "/a", Running: 20, CPU: 10, PeakMemory: 100, Measured: 20}, {Name: "/b", Running: 20, Blocked: 20, CPU: 10, PeakMemory: 100, Measured: 20}},
	} {
		r := NewReport(Groups[by])
		r.Add(rec)
		r.Add(rec)
		if got := r.Rows(); !reflect.DeepEqual(got, want) {
			t.Errorf("by %s: %+v, want %+v", by, got, want)
		}
	}
	if days, err := Days(filepath.Join(t.TempDir(), "none")); days != nil || err != nil {
		t.Errorf("no recordings: %v %v", days, err)
	}
	if !bytes.HasPrefix(framed(t, nil), []byte(mark)) {
		t.Error("no mark")
	}
}
