package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
)

type readinessOptions struct {
	concurrency  int
	serverBin    string
	reportOut    string
	browserSmoke func(workDir, baseURL string) error
}

func parseReadinessFlags(fs *flag.FlagSet, args []string) (readinessOptions, error) {
	var cfg readinessOptions
	scenario := fs.String("scenario", "lan-readiness", "Isolated loopback test: lan-readiness or vps-readiness (alias)")
	fs.IntVar(&cfg.concurrency, "concurrency", 4, "Synthetic participants (1–350)")
	fs.StringVar(&cfg.serverBin, "server-bin", "", "Compiled Aether CBT server (default: build from source)")
	fs.StringVar(&cfg.reportOut, "report-out", "", "Optional Markdown file to append results to")
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if fs.NArg() != 0 || (*scenario != "lan-readiness" && *scenario != "vps-readiness") {
		return cfg, fmt.Errorf("only -scenario=lan-readiness or -scenario=vps-readiness is supported, without positional arguments")
	}
	if cfg.concurrency < 1 || cfg.concurrency > 350 {
		return cfg, fmt.Errorf("readiness test requires 1 to 350 local synthetic participants")
	}
	return cfg, nil
}

func main() {
	cfg, err := parseReadinessFlags(flag.NewFlagSet("readiness", flag.ContinueOnError), os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := runLanReadinessScenario(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "READINESS FAILED: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("READINESS PASSED.")
}
