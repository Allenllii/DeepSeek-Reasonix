package semantix

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// --- ReuseSummary / source aggregation (pure logic) ------------------------

func TestReuseSummaryLine(t *testing.T) {
	if s := (ReuseSummary{}).Line(); s != "" {
		t.Errorf("zero summary Line() = %q, want empty", s)
	}
	got := (ReuseSummary{Hits: 3, SavingsUSD: 0.0042, Sources: []string{"boot-1", "boot-2"}}).Line()
	for _, want := range []string{"📦 3 slices", "💰 $0.0042 saved", "🗂 from: boot-1, boot-2"} {
		if !strings.Contains(got, want) {
			t.Errorf("Line() %q missing %q", got, want)
		}
	}
}

func TestTopSources(t *testing.T) {
	hits := []LookupHit{
		{ID: "1", SourceSession: "boot-2"},
		{ID: "2", SourceSession: "boot-1"},
		{ID: "3", SourceSession: "boot-1"},
		{ID: "4", SourceSession: "boot-3"},
		{ID: "5", SourceSession: "boot-1"},
		{ID: "6", SourceSession: "boot-3"},
		{ID: "7", SourceSession: "boot-4"},
		{ID: "8", SourceSession: "boot-5"},
	}
	got := topSources(hits)
	want := []string{"boot-1", "boot-3", "boot-2"}
	if len(got) != len(want) {
		t.Fatalf("sources = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sources[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	// Empty sessions skipped; no sessions → empty.
	if got := topSources([]LookupHit{{ID: "1"}}); len(got) != 0 {
		t.Errorf("empty sessions: %v", got)
	}
	if got := topSources(nil); len(got) != 0 {
		t.Errorf("nil hits: %v", got)
	}
}

func TestFormatUSD(t *testing.T) {
	cases := []struct{ in float64; want string }{
		{0.0042, "0.0042"},
		{0.12, "0.12"},
		{1.5, "1.5"},
		{0, "0"},
	}
	for _, c := range cases {
		if got := formatUSD(c.in); got != c.want {
			t.Errorf("formatUSD(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

// --- Bridge.Reuse over the real exec path ---------------------------------

// Fixtures the platform wrapper fakes answer with (protocol_test.fakeCLI).
const (
	reuseLookupFixture = `{"ok":true,"command":"lookup","data":[
  {"id":"a","type":"prompt","scope":"project","score":5.5,"zone":"hit","source_session":"boot-1"},
  {"id":"b","type":"result","scope":"project","score":3.0,"zone":"grey","source_session":"boot-1"},
  {"id":"c","type":"context","scope":"project","score":2.0,"zone":"grey","source_session":"boot-2"}
]}`

	usageFixture005 = `{"ok":true,"command":"usage","data":{"events":1,"savings_usd":0.005}}`
	usageFixture01  = `{"ok":true,"command":"usage","data":{"events":1,"savings_usd":0.01}}`
)

// fakeBin writes a fake `semantix` answering every invocation with out
// (platform wrapper, same trick as protocol_test.fakeCLI).
func fakeBin(t *testing.T, out string) string {
	t.Helper()
	return fakeCLI(t, t.TempDir(), out, 0)
}

// dualFake writes a fake `semantix` that answers by command name: lookup →
// lookupOut, anything else (usage) → usageOut. Same platform-wrapper trick
// as protocol_test.fakeCLI, extended with an if/else.
func dualFake(t *testing.T, lookupOut, usageOut string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		path := filepath.Join(t.TempDir(), "semantix.cmd")
		content := "@echo off\r\n" +
			"if \"%1\"==\"lookup\" (" + echoCmdLine(lookupOut) + ") else (" + echoCmdLine(usageOut) + ")\r\n"
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := filepath.Join(t.TempDir(), "semantix")
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	if strings.Contains(lookupOut, "\n") {
		b.WriteString("if [ \"$1\" = lookup ]; then\n")
		for _, line := range strings.Split(lookupOut, "\n") {
			b.WriteString("  echo " + shellQuote(line) + "\n")
		}
		b.WriteString("else\n  echo " + shellQuote(usageOut) + "\nfi\n")
	} else {
		b.WriteString("if [ \"$1\" = lookup ]; then\n  echo " + shellQuote(lookupOut) + "\n")
		b.WriteString("else\n  echo " + shellQuote(usageOut) + "\nfi\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestBridgeReuseHitsAndSources: the lookup side parses hits and aggregates
// top source sessions; the usage side reports the first cumulative snapshot.
func TestBridgeReuseHitsAndSources(t *testing.T) {
	b := NewBridge(Config{Enabled: true, Binary: dualFake(t, reuseLookupFixture, usageFixture005), Budget: 4096})
	sum := b.Reuse(context.Background(), "跑一下测试")
	if sum.Hits != 3 {
		t.Errorf("Hits = %d, want 3", sum.Hits)
	}
	want := []string{"boot-1", "boot-2"}
	if len(sum.Sources) != 2 || sum.Sources[0] != want[0] || sum.Sources[1] != want[1] {
		t.Errorf("Sources = %v, want %v", sum.Sources, want)
	}
	if sum.SavingsUSD != 0.005 {
		t.Errorf("SavingsUSD = %v, want 0.005 (first cumulative snapshot)", sum.SavingsUSD)
	}
}

// TestBridgeReuseSavingsDelta: the usage side attributes only the growth
// between snapshots; the first snapshot takes the full cumulative value.
func TestBridgeReuseSavingsDelta(t *testing.T) {
	ctx := context.Background()
	newBridge := func() *Bridge {
		return NewBridge(Config{Enabled: true, Budget: 4096})
	}

	// First snapshot: full cumulative savings is attributed.
	b := newBridge()
	b.cfg.Binary = dualFake(t, reuseLookupFixture, usageFixture005)
	if got := b.Reuse(ctx, "x").SavingsUSD; got != 0.005 {
		t.Errorf("first snapshot savings = %v, want 0.005", got)
	}
	// Growth 0.005 → 0.01: only the delta is attributed.
	b.cfg.Binary = dualFake(t, reuseLookupFixture, usageFixture01)
	if got := b.Reuse(ctx, "x").SavingsUSD; got != 0.005 {
		t.Errorf("growth delta = %v, want 0.005", got)
	}
	// No growth: nothing to report.
	b.cfg.Binary = dualFake(t, reuseLookupFixture, usageFixture01)
	if got := b.Reuse(ctx, "x").SavingsUSD; got != 0 {
		t.Errorf("no-growth delta = %v, want 0", got)
	}
	// A fresh bridge starts from zero again.
	b2 := newBridge()
	b2.cfg.Binary = dualFake(t, reuseLookupFixture, usageFixture01)
	if got := b2.Reuse(ctx, "x").SavingsUSD; got != 0.01 {
		t.Errorf("fresh bridge savings = %v, want 0.01", got)
	}
}

// TestBridgeReuseFailsSoft: kernel disabled or missing degrades to a zero
// summary — the panel hides and the agent never blocks on the kernel.
func TestBridgeReuseFailsSoft(t *testing.T) {
	// Disabled bridge.
	b := NewBridge(Config{Enabled: false})
	sum := b.Reuse(context.Background(), "x")
	if sum.Hits != 0 || sum.SavingsUSD != 0 || len(sum.Sources) != 0 {
		t.Errorf("disabled bridge summary = %+v, want zero", sum)
	}
	// Missing binary.
	b2 := NewBridge(Config{Enabled: true, Binary: filepath.Join(t.TempDir(), "does-not-exist")})
	sum = b2.Reuse(context.Background(), "x")
	if sum.Hits != 0 || sum.SavingsUSD != 0 {
		t.Errorf("missing binary summary = %+v, want zero", sum)
	}
	// Empty query: no kernel calls at all.
	f := fakeCLI(t, t.TempDir(), reuseLookupFixture, 0)
	b3 := NewBridge(Config{Enabled: true, Binary: f})
	if sum := b3.Reuse(context.Background(), ""); sum.Hits != 0 {
		t.Errorf("empty query summary = %+v, want zero", sum)
	}
}
