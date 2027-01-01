// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package record

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	ending = ".dtr"
	day    = "2006-01-02"
	batch  = 6 // records in a frame
)

// ErrBusy says that another dot-top records already.
var ErrBusy = errors.New("another dot-top is recording here already")

// Recorder appends to a file for each day in a folder of its own.
type Recorder struct {
	Folder string
	Keep   int // days; older recordings are deleted

	lock    *os.File
	pending []Record
	today   string
}

// Open takes the folder: one recorder at a time.
func (r *Recorder) Open() error {
	if err := os.MkdirAll(r.Folder, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(r.Folder, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := exclusive(f); err != nil {
		_ = f.Close()
		return err
	}
	r.lock = f
	return nil
}

// Close writes what is pending and lets the folder go.
func (r *Recorder) Close() error { return errors.Join(r.flush(), r.lock.Close()) }

// Add keeps a record; every minute, and when the day ends, they are written.
func (r *Recorder) Add(rec Record) error {
	if d := time.Unix(rec.Time, 0).Format(day); d != r.today {
		if err := r.flush(); err != nil {
			return err
		}
		r.today = d
		if err := r.forget(); err != nil {
			return err
		}
	}
	r.pending = append(r.pending, rec)
	if len(r.pending) < batch {
		return nil
	}
	return r.flush()
}

func (r *Recorder) flush() error {
	if len(r.pending) == 0 {
		return nil
	}
	b, err := Frame(r.pending)
	r.pending = r.pending[:0]
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(r.Folder, r.today+ending), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}

// forget deletes the recordings that are older than Keep days: only files
// that are named as this package names them.
func (r *Recorder) forget() error {
	days, err := Days(r.Folder)
	if err != nil || r.Keep <= 0 {
		return err
	}
	now, err := time.Parse(day, r.today)
	if err != nil {
		return err
	}
	oldest := now.AddDate(0, 0, 1-r.Keep).Format(day)
	for _, d := range days {
		if d < oldest {
			err = errors.Join(err, os.Remove(filepath.Join(r.Folder, d+ending)))
		}
	}
	return err
}

// Days lists the days that a folder has recordings of, the oldest first.
func Days(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var days []string
	for _, e := range entries {
		d, is := strings.CutSuffix(e.Name(), ending)
		if _, bad := time.Parse(day, d); is && bad == nil && e.Type().IsRegular() {
			days = append(days, d)
		}
	}
	slices.Sort(days)
	return days, err
}

// Size is how much one day has recorded.
type Size struct {
	Day   string
	Bytes int64
}

// Sizes lists the days that a folder has recordings of, the oldest first.
func Sizes(folder string) ([]Size, error) {
	days, err := Days(folder)
	out := make([]Size, 0, len(days))
	for _, d := range days {
		info, gone := os.Stat(filepath.Join(folder, d+ending))
		if gone != nil {
			err = errors.Join(err, gone)
			continue
		}
		out = append(out, Size{d, info.Size()})
	}
	return out, err
}

// Read calls each with the records of the last days, up to and with now's.
func Read(folder string, now time.Time, days int, each func(Record)) (lost int, err error) {
	all, err := Days(folder)
	if err != nil {
		return 0, err
	}
	from, to := now.AddDate(0, 0, 1-days).Format(day), now.Format(day)
	for _, d := range all {
		if d < from || d > to {
			continue
		}
		b, err := os.ReadFile(filepath.Join(folder, d+ending)) // #nosec G304 -- a day, in the folder of the recordings
		if err != nil {
			return lost, err
		}
		lost += Decode(b, each)
	}
	return lost, nil
}
