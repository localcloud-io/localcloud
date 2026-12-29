// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Command localcloud runs clouds on this machine as cloud packs. This is the
// skeleton: it answers version and help; the commands land with the CLI.
package main

import (
	"fmt"
	"io"
	"os"
)

// Version is set at build time.
var Version = "dev"

const usage = `localcloud: clouds on your machine, served as cloud packs

usage:
  localcloud version   print the version
  localcloud help      print this help`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// say writes a line; a failed write to the terminal has nowhere to be
// reported, so it is dropped.
func say(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, format+"\n", a...) //nolint:errcheck // see above
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		say(stderr, "%s", usage)
		return 2
	}
	switch args[0] {
	case "version", "-v", "--version":
		say(stdout, "localcloud %s", Version)
		return 0
	case "help", "-h", "--help":
		say(stdout, "%s", usage)
		return 0
	default:
		say(stderr, "localcloud: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}
