// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"bytes"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// openPair gives both ends of a new pseudo-terminal.
func openPair(t *testing.T) (main, program *os.File) {
	t.Helper()
	main, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	fd := int(main.Fd())
	for _, request := range []uint{unix.TIOCPTYGRANT, unix.TIOCPTYUNLK} {
		if err := unix.IoctlSetInt(fd, request, 0); err != nil {
			t.Fatal(err)
		}
	}
	name := make([]byte, 128)
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, main.Fd(), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))); errno != 0 {
		t.Fatal(errno)
	}
	name, _, _ = bytes.Cut(name, []byte{0})
	program, err = os.OpenFile(string(name), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	return main, program
}

func processes(t *testing.T) int {
	t.Helper()
	all, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

// library is what the tests call of libSystem.
var library = sync.OnceValues(func() (l struct {
	usage    func(pid, flavor int32, info unsafe.Pointer) int32
	pidinfo  func(pid, flavor int32, arg uint64, buf unsafe.Pointer, size int32) int32
	timebase func(info *[2]uint32) int32
}, err error) {
	h, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return l, err
	}
	purego.RegisterLibFunc(&l.usage, h, "proc_pid_rusage")
	purego.RegisterLibFunc(&l.pidinfo, h, "proc_pidinfo")
	purego.RegisterLibFunc(&l.timebase, h, "mach_timebase_info")
	return l, nil
})

// rusage is struct rusage_info_v4 of <sys/resource.h>.
type rusage struct {
	_             [16]byte
	user, system  uint64 // in units of the kernel's clock
	_             [5]uint64
	footprint     uint64 // what Activity Monitor shows as memory
	_             [20]uint64
	mostFootprint uint64
	_             [6]uint64
}

func usageOf(t *testing.T, pid int) (u rusage) {
	t.Helper()
	l, err := library()
	if err != nil {
		t.Fatal(err)
	}
	if l.usage(int32(pid), 4, unsafe.Pointer(&u)) != 0 {
		t.Fatalf("no usage of %d", pid)
	}
	return u
}

// memoryOf is the memory that a process has and the most it had, in KiB.
func memoryOf(t *testing.T, pid int) (now, peak int64) {
	t.Helper()
	u := usageOf(t, pid)
	return int64(u.footprint >> 10), int64(u.mostFootprint >> 10)
}

func usedBy(t *testing.T, pid int) time.Duration {
	t.Helper()
	u := usageOf(t, pid)
	l, _ := library()
	var base [2]uint32
	if l.timebase(&base) != 0 || base[1] == 0 {
		t.Fatal("the clock's unit is unknown")
	}
	return time.Duration(float64(u.user+u.system) * float64(base[0]) / float64(base[1]))
}

// filesOf is how many files, pipes and sockets a process has open.
func filesOf(t *testing.T, pid int) int {
	t.Helper()
	const flavor, each = 1, 8 // PROC_PIDLISTFDS, struct proc_fdinfo
	l, err := library()
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096*each)
	n := l.pidinfo(int32(pid), flavor, 0, unsafe.Pointer(&buf[0]), int32(len(buf)))
	if n <= 0 {
		t.Fatalf("no files of %d", pid)
	}
	return int(n) / each
}
