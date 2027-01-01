// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

// Package mac collects from macOS, through its own system library. It needs
// no C compiler: purego calls the library.
package mac

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// library is what this package calls of libSystem.
type library struct {
	hostSelf    func() uint32
	statistics  func(host uint32, flavor int32, info unsafe.Pointer, count *uint32) int32
	statistic64 func(host uint32, flavor int32, info unsafe.Pointer, count *uint32) int32
	processors  func(host uint32, flavor int32, processors *uint32, info *unsafe.Pointer, count *uint32) int32
	deallocate  func(task uint32, address unsafe.Pointer, size uint64) int32
	loadavg     func(out *float64, n int32) int32
	pidinfo     func(pid, flavor int32, arg uint64, buf unsafe.Pointer, size int32) int32
	timebase    func(info *[2]uint32) int32

	host     uint32
	self     uint32  // this program, to the kernel
	nsPer    float64 // nanoseconds in a unit of the kernel's clock
	pageSize uint64
}

// system opens libSystem once. It is there on every Mac.
var system = sync.OnceValues(func() (*library, error) {
	h, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	l := new(library)
	purego.RegisterLibFunc(&l.hostSelf, h, "mach_host_self")
	purego.RegisterLibFunc(&l.statistics, h, "host_statistics")
	purego.RegisterLibFunc(&l.statistic64, h, "host_statistics64")
	var taskSelf func() uint32
	purego.RegisterLibFunc(&taskSelf, h, "mach_task_self")
	purego.RegisterLibFunc(&l.processors, h, "host_processor_info")
	purego.RegisterLibFunc(&l.deallocate, h, "vm_deallocate")
	purego.RegisterLibFunc(&l.loadavg, h, "getloadavg")
	purego.RegisterLibFunc(&l.pidinfo, h, "proc_pidinfo")
	purego.RegisterLibFunc(&l.timebase, h, "mach_timebase_info")
	var base [2]uint32
	if l.timebase(&base) != 0 || base[1] == 0 {
		return nil, errors.New("mac: the clock's unit is unknown")
	}
	l.host, l.nsPer, l.pageSize = l.hostSelf(), float64(base[0])/float64(base[1]), uint64(unix.Getpagesize()) // #nosec G115 -- positive
	l.self = taskSelf()
	return l, nil
})

// text returns b up to its first zero.
func text(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

func u64(b []byte, at int) uint64 { return binary.LittleEndian.Uint64(b[at:]) }
func u32(b []byte, at int) uint32 { return binary.LittleEndian.Uint32(b[at:]) }

func failed(what string, code int32) error { return fmt.Errorf("mac: %s failed: %d", what, code) }
