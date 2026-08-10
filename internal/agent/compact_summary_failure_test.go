package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"reasonix/internal/event"
	"reasonix/internal/provider"
	"reasonix/internal/tool"
)

// foldableSessionOverForce builds a transcript whose bulk is assistant text, so
// the free prune pass cannot reclaim it and Prepare must reach the summarizer.
func foldableSessionOverForce(turns int) *Session {
	big := strings.Repeat("word ", 400)
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: "sys"},
		{Role: provider.RoleUser, Content: "standing constraint: never change the public API"},
	}
	for range turns {
		msgs = append(msgs,
			provider.Message{Role: provider.RoleAssistant, Content: big},
			provider.Message{Role: provider.RoleUser, Content: "continue"},
		)
	}
	return &Session{Messages: msgs}
}

func agentOverForce(t *testing.T, prov provider.Provider, sess *Session) *Agent {
	t.Helper()
	// The window is wide enough that a folded transcript lands back under the
	// trigger, so a blocked turn can only mean the fold itself failed.
	return New(prov, tool.NewRegistry(), sess, Options{
		ContextWindow:     20000,
		CompactRatio:      0.5,
		CompactForceRatio: 0.5,
		RecentKeep:        2,
		ArchiveDir:        t.TempDir(),
	}, event.Discard)
}

func prepareContext(ctx context.Context, a *Agent, trigger string) error {
	_, err := a.contextManager().Prepare(ctx, ContextPreparePolicy{Trigger: trigger})
	return err
}

// foldRegionOf is the region the next compaction would hand the summarizer.
func foldRegionOf(a *Agent) []provider.Message {
	msgs := a.foldSource(a.session.Messages)
	head, start, ok := a.planFoldRegion(msgs)
	if !ok {
		return nil
	}
	_, _, _, fold := a.partitionFoldForProjection(msgs[head:start])
	return fold
}

// projectionTokens reports what the model would actually see.
func projectionTokens(a *Agent) int {
	msgs, _ := a.session.snapshotMessagesVersion()
	return estimateMessagesTokens(provider.ModelMessages(modelVisibleFromProjection(a.compactionState.Projection, msgs)))
}

// A summarizer that never answers must not strand the turn: above the force
// ratio the summary call is the only path out, so its failure has to degrade to
// a mechanical fold rather than leave the context unfreed.
func TestSummarizerTimeoutAtForceThresholdDegradesInsteadOfBlocking(t *testing.T) {
	sess := foldableSessionOverForce(6)
	a := agentOverForce(t, &fakeProvider{hang: true}, sess)
	before := estimateMessagesTokens(provider.ModelMessages(sess.Messages))
	if tokens, budget := summaryInputTokens(foldRegionOf(a)), a.summaryInputBudget(""); tokens > budget {
		t.Fatalf("fixture fold is %d tokens over a %d budget; this is the span path, not one call", tokens, budget)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	if err := prepareContext(ctx, a, CompactionTriggerPressure); err != nil {
		t.Fatalf("prepare = %v, want a degraded fold instead of a hard failure", err)
	}
	after := projectionTokens(a)
	t.Logf("degraded fold: est %d -> %d tokens, mode=%q", before, after, a.compactionState.LastMode)
	if after >= before {
		t.Fatalf("degraded fold freed no context: %d -> %d", before, after)
	}
	if a.compactionState.LastMode != CompactionModeDegraded {
		t.Errorf("LastMode = %q, want %q", a.compactionState.LastMode, CompactionModeDegraded)
	}
	if !strings.Contains(extractLatestSummary(a.compactionState.Projection.Messages), "summary was unavailable") {
		t.Error("degraded projection does not tell the model the summary is missing")
	}
}

// Overflow is the trigger that reports ErrCompactionRequired, so it is where a
// failed summary turns into "context exceeds provider limit and compaction
// failed" and blocks every further message. A mechanical fold answers it.
func TestOverflowSummarizerFailureDegradesInsteadOfBlockingTheTurn(t *testing.T) {
	sess := foldableSessionOverForce(6)
	a := agentOverForce(t, &fakeProvider{streamErr: errors.New("provider down")}, sess)
	before := estimateMessagesTokens(provider.ModelMessages(sess.Messages))

	if err := prepareContext(context.Background(), a, CompactionTriggerOverflow); err != nil {
		t.Fatalf("prepare = %v, want a degraded fold instead of ErrCompactionRequired", err)
	}
	if after := projectionTokens(a); after >= before {
		t.Fatalf("degraded fold freed no context: %d -> %d", before, after)
	}
	if a.compactionState.LastMode != CompactionModeDegraded {
		t.Errorf("LastMode = %q, want %q", a.compactionState.LastMode, CompactionModeDegraded)
	}
}

// The span path is what users actually hit ("span 2 of 2"): a fold too large for
// one call is split, fails on a span, and that wrapped error must degrade the
// same way a single-call failure does.
func TestSummarizerFailureOnSpanPathDegrades(t *testing.T) {
	sess := foldableSessionOverForce(40)
	a := agentOverForce(t, &fakeProvider{streamErr: errors.New("provider exploded")}, sess)
	if spans := len(splitIntoSummarySpans(foldRegionOf(a), a.summaryInputBudget(""))); spans < 2 {
		t.Fatalf("fixture folds in %d span(s); the span path is not exercised", spans)
	}

	if err := prepareContext(context.Background(), a, CompactionTriggerPressure); err != nil {
		t.Fatalf("prepare = %v, want a degraded fold", err)
	}
	if a.compactionState.LastMode != CompactionModeDegraded {
		t.Errorf("LastMode = %q, want %q", a.compactionState.LastMode, CompactionModeDegraded)
	}
}

// Cancellation is the user's decision, not a summarizer failure: it must keep
// its error and leave the projection alone.
func TestCallerCancellationDoesNotDegrade(t *testing.T) {
	sess := foldableSessionOverForce(6)
	a := agentOverForce(t, &fakeProvider{hang: true}, sess)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := prepareContext(ctx, a, CompactionTriggerOverflow); err == nil {
		t.Fatal("cancelled prepare reported success")
	}
	if a.compactionState.LastMode == CompactionModeDegraded {
		t.Error("cancellation installed a degraded fold; it should change nothing")
	}
}
