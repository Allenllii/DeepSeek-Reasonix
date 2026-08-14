package agent

import (
	"context"
	"testing"
	"time"

	"reasonix/internal/event"
	"reasonix/internal/provider"
	"reasonix/internal/semantix"
	"reasonix/internal/tool"
)

// TestPlanBatchesBrokenGroupsFallBack pins the defensive fallback in
// planBatches: a scheduler plan that cannot be mapped back onto the calls
// list (duplicate or empty call ids, e.g. calls constructed without IDs)
// must fall back to the static grouping instead of producing an out-of-range
// batch that panics the round.
func TestPlanBatchesBrokenGroupsFallBack(t *testing.T) {
	reg := tool.NewRegistry()
	reg.Add(fakeTool{name: "a", readOnly: true})
	reg.Add(fakeTool{name: "b", readOnly: true})
	reg.Add(fakeTool{name: "c", readOnly: true})
	a := New(nil, reg, NewSession(""), Options{}, event.Discard)

	calls := []provider.ToolCall{
		{Name: "a"}, // no CallID: all three collide in the id→index map
		{Name: "b"},
		{Name: "c"},
	}
	// The scheduler happily groups all three read-only calls; the ids are
	// empty so the id→index map points every group member at the last index.
	plan := semantix.RoundPlan{ParallelGroups: [][]string{{"", "", ""}}}
	batches := a.planBatches(calls, plan)
	if len(batches) != 1 || batches[0].start != 0 || batches[0].end != 3 || !batches[0].parallel {
		t.Fatalf("fallback batches = %+v, want one static [0,3) parallel batch", batches)
	}

	// A plan referencing an unknown id is also dropped wholesale.
	plan = semantix.RoundPlan{ParallelGroups: [][]string{{"nope"}}}
	batches = a.planBatches(calls, plan)
	if len(batches) != 1 || batches[0].start != 0 || batches[0].end != 3 {
		t.Fatalf("unknown-id fallback batches = %+v, want one static batch", batches)
	}
}

// TestExecuteBatchEmptyCallIDs runs the real round path that used to panic:
// three read-only calls without CallIDs go through the scheduler plan and
// must still execute every call exactly once.
func TestExecuteBatchEmptyCallIDs(t *testing.T) {
	reg := tool.NewRegistry()
	calls := int32(0)
	reg.Add(fakeTool{name: "a", readOnly: true, delay: 5 * time.Millisecond, calls: &calls})
	reg.Add(fakeTool{name: "b", readOnly: true, delay: 5 * time.Millisecond, calls: &calls})
	reg.Add(fakeTool{name: "c", readOnly: true, delay: 5 * time.Millisecond, calls: &calls})

	a := New(nil, reg, NewSession(""), Options{}, event.Discard)
	batch := a.executeBatch(context.Background(), &a.turn, []provider.ToolCall{
		{Name: "a"}, {Name: "b"}, {Name: "c"},
	})
	if calls != 3 {
		t.Errorf("dispatched %d calls, want 3", calls)
	}
	if len(batch.results) != 3 {
		t.Errorf("results = %d, want 3", len(batch.results))
	}
}
