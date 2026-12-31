// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

// Package record keeps what dot-top measured, and reports on it.
//
// A recording is a row of frames, each with a minute of records: the mark
// "DTR1", the length and the CRC-32C of what follows (big endian), and the
// records as JSON lines, compressed with DEFLATE. A frame needs no other, so
// damage costs the frames it is in and nothing else.
package record

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
)

// Record is what was measured at one time.
type Record struct {
	Time    int64              `json:"t"` // seconds since 1970
	Seconds int                `json:"s"` // how long it stands for
	Metrics map[string]float64 `json:"m,omitempty"`
	Agents  []Agent            `json:"a,omitempty"`
}

// Agent is what one session of an AI tool did and took.
type Agent struct {
	Tool   string   `json:"tool"`
	Folder string   `json:"dir"`
	State  string   `json:"state"`
	Model  string   `json:"model,omitempty"` // empty: nobody can tell
	CPU    *float64 `json:"cpu,omitempty"`   // percent of a core; nil: nobody can tell
	Memory *uint64  `json:"mem,omitempty"`   // bytes; nil as well
}

const (
	mark   = "DTR1"
	header = len(mark) + 8
	most   = 4 << 20 // bytes of a frame, compressed or not: a wrong length asks for no more
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// Frame encodes records.
func Frame(records []Record) ([]byte, error) {
	var body bytes.Buffer
	z, err := flate.NewWriter(&body, flate.BestCompression)
	if err != nil {
		return nil, err
	}
	lines := json.NewEncoder(z)
	for i := range records {
		if err := lines.Encode(&records[i]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	if body.Len() > most {
		return nil, fmt.Errorf("record: a frame of %d bytes is too long", body.Len())
	}
	out := make([]byte, 0, header+body.Len())
	out = append(out, mark...)
	out = binary.BigEndian.AppendUint32(out, uint32(body.Len())) // #nosec G115 -- at most 4 MiB
	out = binary.BigEndian.AppendUint32(out, crc32.Checksum(body.Bytes(), castagnoli))
	return append(out, body.Bytes()...), nil
}

// Decode calls each with every record that can be read, in their order, and
// returns how many bytes belong to none: after a power cut, or damage.
func Decode(b []byte, each func(Record)) (lost int) {
	for len(b) > 0 {
		n, records := frame(b)
		if n == 0 {
			// Look for the next mark, behind the byte that is no frame's.
			next := bytes.Index(b[1:], []byte(mark))
			if next < 0 {
				return lost + len(b)
			}
			n = next + 1
			lost += n
		}
		for _, r := range records {
			each(r)
		}
		b = b[n:]
	}
	return lost
}

// frame reads the frame that b begins with; its length is 0 for none.
func frame(b []byte) (length int, records []Record) {
	if len(b) < header || string(b[:len(mark)]) != mark {
		return 0, nil
	}
	size := int(binary.BigEndian.Uint32(b[len(mark):]))
	if size > most || size > len(b)-header {
		return 0, nil
	}
	body := b[header : header+size]
	if crc32.Checksum(body, castagnoli) != binary.BigEndian.Uint32(b[len(mark)+4:]) {
		return 0, nil
	}
	lines := bufio.NewReader(io.LimitReader(flate.NewReader(bytes.NewReader(body)), most))
	for decoder := json.NewDecoder(lines); ; {
		var r Record
		if err := decoder.Decode(&r); err != nil {
			return header + size, records
		}
		records = append(records, r)
	}
}
