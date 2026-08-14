package semantix

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// execCLI is the kernel subprocess boundary. It is a var so tests can swap
// in a fake that returns fixture output and records argv — every kernel
// interaction in this package funnels through it.
var execCLI = runCLI

// runCLI runs one kernel CLI invocation with a 3s safety cap and returns
// its stdout, or "" on any failure (binary missing, timeout, non-zero exit).
// Every kernel interaction is soft: a broken kernel must never block the
// agent main loop (fail-open, architecture §10-8).
func runCLI(ctx context.Context, binary string, args []string) string {
	if binary == "" {
		binary = "semantix"
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, args...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

// Inject runs the kernel's L2 injector and returns the [semantix-reuse] block
// for query, or "" when the kernel is unavailable/times out (soft degrade).
func Inject(ctx context.Context, binary, query string, budget int) string {
	if query == "" {
		return ""
	}
	args := []string{"inject", "--query", query}
	if budget > 0 {
		args = append(args, "--budget", fmt.Sprint(budget))
	}
	return execCLI(ctx, binary, args)
}
