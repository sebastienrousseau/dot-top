// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package mac

import (
	"context"
	"sync"
	"time"

	"github.com/ebitengine/purego"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// registry is what this package calls of IOKit and CoreFoundation, and the
// names it looks up, made once.
type registry struct {
	matching func(class string) uintptr
	services func(port uint32, matching uintptr, iterator *uint32) int32
	next     func(iterator uint32) uint32
	release  func(object uint32) int32
	property func(entry uint32, key, allocator uintptr, options uint32) uintptr

	makeString func(allocator uintptr, s string, encoding uint32) uintptr
	value      func(dictionary, key uintptr) uintptr
	number     func(number uintptr, kind int64, out *int64) bool
	free       func(object uintptr)

	statistics, read, written       uintptr
	performance, utilization, inUse uintptr
}

var devices = sync.OnceValues(func() (*registry, error) {
	kit, err := purego.Dlopen("/System/Library/Frameworks/IOKit.framework/IOKit", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	r := new(registry)
	purego.RegisterLibFunc(&r.matching, kit, "IOServiceMatching")
	purego.RegisterLibFunc(&r.services, kit, "IOServiceGetMatchingServices")
	purego.RegisterLibFunc(&r.next, kit, "IOIteratorNext")
	purego.RegisterLibFunc(&r.release, kit, "IOObjectRelease")
	purego.RegisterLibFunc(&r.property, kit, "IORegistryEntryCreateCFProperty")
	purego.RegisterLibFunc(&r.makeString, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&r.value, cf, "CFDictionaryGetValue")
	purego.RegisterLibFunc(&r.number, cf, "CFNumberGetValue")
	purego.RegisterLibFunc(&r.free, cf, "CFRelease")
	const utf8 = 0x08000100
	r.statistics = r.makeString(0, "Statistics", utf8)
	r.read = r.makeString(0, "Bytes (Read)", utf8)
	r.written = r.makeString(0, "Bytes (Write)", utf8)
	r.performance = r.makeString(0, "PerformanceStatistics", utf8)
	r.utilization = r.makeString(0, "Device Utilization %", utf8)
	r.inUse = r.makeString(0, "In use system memory", utf8)
	return r, nil
})

// each calls do with the dictionary under the key, for every device of the
// class that has one.
func (r *registry) each(class string, key uintptr, do func(dictionary uintptr)) error {
	var found uint32
	// It takes the dictionary that matching made: there is nothing to free.
	if code := r.services(0, r.matching(class), &found); code != 0 {
		return failed("IOServiceGetMatchingServices", code)
	}
	defer r.release(found)
	for device := r.next(found); device != 0; device = r.next(found) {
		if d := r.property(device, key, 0, 0); d != 0 {
			do(d)
			r.free(d)
		}
		r.release(device)
	}
	return nil
}

// Disk collects the bytes read from and written to all disks. What goes to
// a mounted disk image counts for it and for the disk it is on.
type Disk struct{ flow collect.Flow }

// Name implements collect.Collector.
func (*Disk) Name() string { return "disk" }

// Interval implements collect.Collector.
func (*Disk) Interval() time.Duration { return time.Second }

// Caps implements collect.Collector.
func (*Disk) Caps() collect.Capabilities {
	return collect.Capabilities{{Metric: "disk.read", Supported: true}, {Metric: "disk.write", Supported: true}}
}

// Collect implements collect.Collector.
func (d *Disk) Collect(_ context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	r, err := devices()
	if err != nil {
		return err
	}
	var read, written uint64
	err = r.each("IOBlockStorageDriver", r.statistics, func(s uintptr) {
		read += r.count(s, r.read)
		written += r.count(s, r.written)
	})
	if err != nil {
		return err
	}
	d.flow.Add(dst, "disk.read", "disk.write", read, written)
	return nil
}

func (r *registry) count(dictionary, key uintptr) uint64 {
	const int64Type = 4 // kCFNumberSInt64Type
	var n int64
	if v := r.value(dictionary, key); v == 0 || !r.number(v, int64Type, &n) || n < 0 {
		return 0
	}
	return uint64(n)
}
