package semantix

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// Inject runs the kernel's L2 injector and returns the [semantix-reuse] block
// for query, or "" when the kernel is unavailable/times out (soft degrade).
func Inject(ctx context.Context, binary, query string, budget int) string {
	if binary == "" {
		binary = "semantix"
	}
	if query == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	args := []string{"inject", "--query", query}
	if budget > 0 {
		args = append(args, "--budget", fmt.Sprint(budget))
	}
	out, err := exec.CommandContext(ctx, binary, args...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}
