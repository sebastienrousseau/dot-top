// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package mac

import (
	"bytes"
	"context"
	"math"
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// Processes lists every process, as ps does. macOS tells what a process of
// another user takes only to root: those are marked Closed.
type Processes struct {
	// Folders names the programs whose working folder is read as well.
	Folders    map[string]bool
	last, next map[identity]uint64
	at         time.Time
}

type identity struct {
	pid   int
	start uint64
}

// Name implements collect.Collector.
func (*Processes) Name() string { return "proc" }

// Interval implements collect.Collector.
func (*Processes) Interval() time.Duration { return 2 * time.Second }

// Caps implements collect.Collector.
func (*Processes) Caps() collect.Capabilities {
	return collect.Capabilities{{Metric: "proc", Supported: true}}
}

// Collect implements collect.Collector.
func (p *Processes) Collect(ctx context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	l, err := system()
	if err != nil {
		return err
	}
	all, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return err
	}
	if p.last == nil {
		p.last, p.next = make(map[identity]uint64), make(map[identity]uint64)
	}
	clear(p.next)
	elapsed := float64(dst.Time.Sub(p.at).Nanoseconds())
	for i := range all {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		proc := known(&all[i])
		p.measure(l, &proc, elapsed)
		if p.Folders[proc.Name] {
			proc.Folder = l.folder(proc.PID)
		}
		dst.Processes = append(dst.Processes, proc)
	}
	p.last, p.next, p.at = p.next, p.last, dst.Time
	return nil
}

// measure adds what a process takes, where macOS tells.
func (p *Processes) measure(l *library, proc *collect.Process, elapsed float64) {
	used, ok := l.takes(proc)
	if !ok {
		proc.Closed = true
		return
	}
	id := identity{proc.PID, proc.Start}
	if before, seen := p.last[id]; seen && used >= before && elapsed > 0 {
		proc.CPU = 100 * float64(used-before) * l.nsPer / elapsed
	}
	p.next[id] = used
}

// known is what the list itself says of a process.
func known(k *unix.KinfoProc) collect.Process {
	const states = "?IRSTZ" // SIDL, SRUN, SSLEEP, SSTOP, SZOMB
	state := byte('?')
	if s := int(k.Proc.P_stat); s > 0 && s < len(states) {
		state = states[s]
	}
	return collect.Process{
		PID: int(k.Proc.P_pid), PPID: int(k.Eproc.Ppid), Start: started(k),
		Name: text(k.Proc.P_comm[:]), State: state, CPU: math.NaN(),
	}
}

func started(k *unix.KinfoProc) uint64 {
	return uint64(k.Proc.P_starttime.Sec)*1e6 + uint64(k.Proc.P_starttime.Usec) // #nosec G115 -- after 1970
}

// taskInfo is struct proc_taskinfo of <sys/proc_info.h>.
type taskInfo struct {
	virtual, resident, user, system uint64
	threadsUser, threadsSystem      uint64
	counts                          [9]int32
	threads, running, priority      int32
}

func (l *library) task(pid int) (t taskInfo, ok bool) {
	const flavor = 4 // PROC_PIDTASKINFO
	size := int32(unsafe.Sizeof(t))
	// The call comes first, on a line of its own: in one return, t could be
	// copied before it is filled.
	got := l.pidinfo(int32(pid), flavor, 0, unsafe.Pointer(&t), size) // #nosec G103 G115 -- t has that size; PIDs fit
	return t, got == size
}

// takes fills in the memory of a process and returns the processor time it
// used. For macOS every process that lives is running: whether a thread of
// it really runs tells R from S, as in ps.
func (l *library) takes(p *collect.Process) (used uint64, ok bool) {
	t, ok := l.task(p.PID)
	if !ok {
		return 0, false
	}
	p.RSS = t.resident
	if p.State == 'R' && t.running == 0 {
		p.State = 'S'
	}
	return t.user + t.system, true
}

// folder is where a process works, or empty when macOS does not tell.
func (l *library) folder(pid int) string {
	const flavor, path = 9, 152 // PROC_PIDVNODEPATHINFO; the path follows a struct vnode_info
	var b [2 * (path + 1024)]byte
	size := int32(len(b))
	if l.pidinfo(int32(pid), flavor, 0, unsafe.Pointer(&b), size) != size { // #nosec G103 G115 -- b has that size; PIDs fit
		return ""
	}
	return text(b[path : path+1024])
}

// StartOf returns when a process started, in microseconds.
func StartOf(pid int) (uint64, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, err
	}
	return started(k), nil
}

// Detail is what a person wants to know about one process.
type Detail struct {
	Command, Folder, User string
	Threads               int // 0: macOS does not tell
}

// DetailOf reads the Detail of a process if it still is the one that started
// at start.
func DetailOf(pid int, start uint64) (d Detail, ok bool) {
	l, err := system()
	if err != nil {
		return d, false
	}
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || started(k) != start {
		return d, false
	}
	d.User = strconv.FormatUint(uint64(k.Eproc.Ucred.Uid), 10)
	d.Folder = l.folder(pid)
	if t, ok := l.task(pid); ok {
		d.Threads = int(t.threads)
	}
	if b, err := unix.SysctlRaw("kern.procargs2", pid); err == nil {
		d.Command = arguments(b)
	}
	now, err := StartOf(pid)
	return d, err == nil && now == start
}

// arguments reads what kern.procargs2 gives: how many there are, the path of
// the program, zeros, and then each argument with a zero behind it. The
// environment, which can hold secrets, comes after them and is not read.
func arguments(b []byte) string {
	if len(b) < 4 {
		return ""
	}
	n := int(u32(b, 0))
	_, rest, _ := bytes.Cut(b[4:], []byte{0})
	rest = bytes.TrimLeft(rest, "\x00")
	var out []byte
	for ; n > 0 && len(rest) > 0; n-- {
		var arg []byte
		arg, rest, _ = bytes.Cut(rest, []byte{0})
		out = append(append(out, arg...), ' ')
	}
	return string(bytes.TrimSpace(out))
}
