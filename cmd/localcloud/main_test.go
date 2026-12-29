// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	cases := []struct {
		out   string
		inErr string
		args  []string
		code  int
	}{
		{args: []string{"version"}, code: 0, out: "localcloud dev"},
		{args: []string{"help"}, code: 0, out: "usage:"},
		{args: nil, code: 2, inErr: "usage:"},
		{args: []string{"nope"}, code: 2, inErr: `unknown command "nope"`},
	}
	for _, c := range cases {
		var out, errb bytes.Buffer
		if code := run(c.args, &out, &errb); code != c.code {
			t.Errorf("run(%q) = %d, want %d", c.args, code, c.code)
		}
		if !strings.Contains(out.String(), c.out) || !strings.Contains(errb.String(), c.inErr) {
			t.Errorf("run(%q): stdout %q, stderr %q", c.args, out.String(), errb.String())
		}
	}
}
