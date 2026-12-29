// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package logs

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

func frame(stream byte, s string) []byte {
	hdr := make([]byte, 8, 8+len(s))
	hdr[0] = stream
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(s))) //nolint:gosec // a short test string
	return append(hdr, s...)
}

func TestDemux(t *testing.T) {
	var raw bytes.Buffer
	raw.Write(frame(1, "one\ntw"))
	raw.Write(frame(2, "o\n"))
	raw.Write(frame(1, "three\n"))
	got, err := io.ReadAll(demux(io.NopCloser(&raw)))
	if err != nil || string(got) != "one\ntwo\nthree\n" {
		t.Errorf("demux = %q, %v", got, err)
	}
}

func TestCopyAllPrefixesOnlyMany(t *testing.T) {
	var out bytes.Buffer
	if err := copyAll(
		[]stream{{name: "a", r: io.NopCloser(strings.NewReader("x\n"))}},
		&out,
	); err != nil ||
		out.String() != "x\n" {
		t.Errorf("one stream: %q, %v", out.String(), err)
	}
	out.Reset()
	err := copyAll([]stream{
		{name: "b", r: io.NopCloser(strings.NewReader("2\n"))},
		{name: "a", r: io.NopCloser(strings.NewReader("1\n"))},
	}, &out)
	if err != nil || !strings.Contains(out.String(), "a | 1\n") || !strings.Contains(out.String(), "b | 2\n") {
		t.Errorf("two streams: %q, %v", out.String(), err)
	}
}
