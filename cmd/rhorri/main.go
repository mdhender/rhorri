// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Command rhorri runs the Olympia: The Age of Gods (TAG) game engine.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/peterbourgon/ff/v4"
	"github.com/peterbourgon/ff/v4/ffhelp"

	"rhorri"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	rootFlags := ff.NewFlagSet("rhorri")

	versionCmd := &ff.Command{
		Name:      "version",
		Usage:     "rhorri version",
		ShortHelp: "Print the rhorri version",
		Exec: func(_ context.Context, _ []string) error {
			_, err := fmt.Fprintf(stdout, "rhorri %s\n", rhorri.Version())
			return err
		},
	}

	checkFlags := ff.NewFlagSet("check")
	storeDir := checkFlags.StringLong("store", "", "path to the JSON world store directory")
	checkCmd := &ff.Command{
		Name:      "check",
		Usage:     "rhorri check --store <dir>",
		ShortHelp: "Validate structural integrity of a JSON world store",
		Flags:     checkFlags,
		Exec: func(_ context.Context, _ []string) error {
			if *storeDir == "" {
				return fmt.Errorf("missing required flag --store")
			}
			w, err := store.Load(*storeDir)
			if err != nil {
				return err
			}
			diags := world.Check(w)
			if len(diags) > 0 {
				for _, d := range diags {
					_, _ = fmt.Fprintln(stderr, d.String())
				}
				return fmt.Errorf("world check failed with %d diagnostic(s)", len(diags))
			}
			_, err = fmt.Fprintf(stdout, "ok (%d entities)\n", w.Count())
			return err
		},
	}

	rootCmd := &ff.Command{
		Name:        "rhorri",
		Usage:       "rhorri <subcommand> [flags]",
		ShortHelp:   "Olympia: The Age of Gods (TAG) engine",
		Flags:       rootFlags,
		Subcommands: []*ff.Command{versionCmd, checkCmd},
	}

	err := rootCmd.ParseAndRun(ctx, args)
	if err == nil {
		return 0
	}
	if errors.Is(err, ff.ErrHelp) {
		_, _ = fmt.Fprintf(stdout, "%s\n", ffhelp.Command(rootCmd))
		return 0
	}
	if errors.Is(err, ff.ErrNoExec) {
		_, _ = fmt.Fprintf(stderr, "%s\n", ffhelp.Command(rootCmd))
		return 2
	}
	_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
	return 1
}
