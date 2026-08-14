package semantix

import (
	"context"
	"strings"
	"testing"
)

// --- pure parse tests -----------------------------------------------------

func TestParseLookupEnvelope(t *testing.T) {
	out := `{"ok":true,"command":"lookup","data":[
  {"id":"a","type":"prompt","scope":"project","score":5.5,"zone":"hit","source_session":"boot-1"},
  {"id":"b","type":"result","scope":"user","score":3.2,"zone":"grey","source_session":"boot-1"},
  {"id":"c","type":"context","scope":"project","score":2.0,"zone":"grey","source_session":"boot-2"}
]}`
	hits := parseLookupEnvelope(out)
	if len(hits) != 3 {
		t.Fatalf("hits = %d, want 3", len(hits))
	}
	if hits[0].ID != "a" || hits[0].Zone != "hit" || hits[0].SourceSession != "boot-1" {
		t.Errorf("hit[0] = %+v", hits[0])
	}
	if hits[2].SourceSession != "boot-2" {
		t.Errorf("hit[2].SourceSession = %q", hits[2].SourceSession)
	}
}

func TestParseLookupEnvelopeTolerant(t *testing.T) {
	// Kernel without U30: no source_session field — parse still succeeds.
	out := `{"ok":true,"command":"lookup","data":[{"id":"a","type":"prompt","scope":"project","score":1.0,"zone":"hit"}]}`
	hits := parseLookupEnvelope(out)
	if len(hits) != 1 || hits[0].SourceSession != "" {
		t.Fatalf("hits = %+v, want 1 hit without source_session", hits)
	}
	// Malformed / error envelope → soft empty.
	if hits := parseLookupEnvelope(""); len(hits) != 0 {
		t.Errorf("empty out: %v", hits)
	}
	if hits := parseLookupEnvelope("not json"); len(hits) != 0 {
		t.Errorf("garbage: %v", hits)
	}
	if hits := parseLookupEnvelope(`{"ok":false,"error":{"code":1,"message":"boom"}}`); len(hits) != 0 {
		t.Errorf("error envelope: %v", hits)
	}
}

func TestParseUsageSavings(t *testing.T) {
	out := `{"ok":true,"command":"usage","data":{"events":10,"savings_usd":0.0042}}`
	if got := parseUsageSavings(out); got != 0.0042 {
		t.Errorf("savings = %v, want 0.0042", got)
	}
	if got := parseUsageSavings(`{"ok":true,"command":"usage","data":{}}`); got != 0 {
		t.Errorf("empty data = %v, want 0", got)
	}
	if got := parseUsageSavings(""); got != 0 {
		t.Errorf("empty out = %v, want 0", got)
	}
	if got := parseUsageSavings(`{"ok":false}`); got != 0 {
		t.Errorf("error envelope = %v, want 0", got)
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

// --- Bridge over a faked kernel CLI ---------------------------------------

// fakeCLI is a scriptable execCLI replacement: it records argv and returns
// fixture output per command, so Bridge tests run identically on every
// platform without spawning real processes.
type fakeCLI struct {
	lookupOut string // lookup --json stdout
	usageOut  string // usage --json stdout
	calls     []string
}

func (f *fakeCLI) exec(ctx context.Context, binary string, args []string) string {
	f.calls = append(f.calls, strings.Join(args, " "))
	if len(args) == 0 {
		return ""
	}
	switch args[0] {
	case "lookup":
		return f.lookupOut
	case "usage":
		return f.usageOut
	}
	return ""
}

const fixtureLookup = `{"ok":true,"command":"lookup","data":[
  {"id":"a","type":"prompt","scope":"project","score":5.5,"zone":"hit","source_session":"boot-1"},
  {"id":"b","type":"result","scope":"project","score":3.0,"zone":"grey","source_session":"boot-1"},
  {"id":"c","type":"context","scope":"project","score":2.0,"zone":"grey","source_session":"boot-2"}
]}`

const fixtureLookupNoSession = `{"ok":true,"command":"lookup","data":[
  {"id":"a","type":"prompt","scope":"project","score":5.5,"zone":"hit"},
  {"id":"b","type":"result","scope":"project","score":3.0,"zone":"grey"}
]}`

func withFakeCLI(t *testing.T, f *fakeCLI) *Bridge {
	t.Helper()
	old := execCLI
	execCLI = f.exec
	t.Cleanup(func() { execCLI = old })
	return NewBridge(Config{Enabled: true, Inject: true, Binary: "fake-semantix", Budget: 4096})
}

func TestBridgeReuse(t *testing.T) {
	f := &fakeCLI{lookupOut: fixtureLookup, usageOut: `{"ok":true,"command":"usage","data":{"savings_usd":0.005}}`}
	b := withFakeCLI(t, f)

	ctx := context.Background()
	first := b.Reuse(ctx, "跑一下测试")
	if first.Hits != 3 {
		t.Errorf("first.Hits = %d, want 3", first.Hits)
	}
	want := []string{"boot-1", "boot-2"}
	if len(first.Sources) != 2 || first.Sources[0] != want[0] || first.Sources[1] != want[1] {
		t.Errorf("first.Sources = %v, want %v", first.Sources, want)
	}
	// First snapshot: the whole cumulative savings is attributed to this turn.
	if first.SavingsUSD != 0.005 {
		t.Errorf("first.SavingsUSD = %v, want 0.005", first.SavingsUSD)
	}

	// Second turn: cumulative grows, only the delta is attributed.
	f.usageOut = `{"ok":true,"command":"usage","data":{"savings_usd":0.01}}`
	second := b.Reuse(ctx, "跑一下测试")
	if second.Hits != 3 {
		t.Errorf("second.Hits = %d, want 3", second.Hits)
	}
	if second.SavingsUSD != 0.005 {
		t.Errorf("second.SavingsUSD = %v, want 0.005 (delta)", second.SavingsUSD)
	}

	// Savings that did not grow contributes nothing.
	if third := b.Reuse(ctx, "跑一下测试"); third.SavingsUSD != 0 {
		t.Errorf("third.SavingsUSD = %v, want 0 (no growth)", third.SavingsUSD)
	}
}

func TestBridgeReuseArgv(t *testing.T) {
	f := &fakeCLI{lookupOut: fixtureLookup, usageOut: `{"ok":true,"command":"usage","data":{"savings_usd":0}}`}
	b := withFakeCLI(t, f)
	b.Reuse(context.Background(), "跑一下测试")

	wantLookup := "lookup --query 跑一下测试 --limit 5 --scope project --json"
	wantUsage := "usage --json"
	lookupSeen, usageSeen := false, false
	for _, c := range f.calls {
		if c == wantLookup {
			lookupSeen = true
		}
		if c == wantUsage {
			usageSeen = true
		}
	}
	if !lookupSeen {
		t.Errorf("lookup argv = %v, want %q", f.calls, wantLookup)
	}
	if !usageSeen {
		t.Errorf("usage argv = %v, want %q", f.calls, wantUsage)
	}
}

func TestBridgeReuseNoSessionField(t *testing.T) {
	// Kernel without U30: hits parse, sources degrade to empty.
	f := &fakeCLI{lookupOut: fixtureLookupNoSession, usageOut: `{"ok":true,"command":"usage","data":{"savings_usd":0}}`}
	b := withFakeCLI(t, f)
	sum := b.Reuse(context.Background(), "x")
	if sum.Hits != 2 {
		t.Errorf("Hits = %d, want 2", sum.Hits)
	}
	if len(sum.Sources) != 0 {
		t.Errorf("Sources = %v, want empty (no source_session)", sum.Sources)
	}
}

func TestBridgeReuseFailsSoft(t *testing.T) {
	// Kernel disabled → zero summary, panel hidden.
	b := NewBridge(Config{Enabled: false})
	sum := b.Reuse(context.Background(), "x")
	if sum.Hits != 0 || sum.SavingsUSD != 0 || len(sum.Sources) != 0 {
		t.Errorf("disabled bridge summary = %+v, want zero", sum)
	}
	// Kernel errors → zero summary, no panic, no state left behind.
	f := &fakeCLI{lookupOut: "", usageOut: ""}
	b2 := withFakeCLI(t, f)
	sum = b2.Reuse(context.Background(), "x")
	if sum.Hits != 0 || sum.SavingsUSD != 0 {
		t.Errorf("broken kernel summary = %+v, want zero", sum)
	}
}

func TestBridgeReuseEmptyQuery(t *testing.T) {
	f := &fakeCLI{}
	b := withFakeCLI(t, f)
	if sum := b.Reuse(context.Background(), ""); sum.Hits != 0 {
		t.Errorf("empty query summary = %+v, want zero", sum)
	}
	if len(f.calls) != 0 {
		t.Errorf("empty query must not hit the kernel, got %v", f.calls)
	}
}
