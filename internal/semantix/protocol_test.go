package semantix

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeCLI writes a tiny `semantix` stand-in that answers every invocation
// with the given stdout (and exits with `code`). The script is generated per
// platform (sh on unix, cmd on windows) so the test exercises the real
// exec path without requiring the kernel binary to be installed.
func fakeCLI(t *testing.T, dir string, stdout string, code int) string {
	t.Helper()
	name := "semantix"
	if runtime.GOOS == "windows" {
		name = "semantix.cmd"
		content := "@echo off\r\n" + echoCmdLine(stdout) + "\r\n"
		if code != 0 {
			content += "exit /b " + itoa(code) + "\r\n"
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	content := "#!/bin/sh\n"
	for _, line := range strings.Split(stdout, "\n") {
		content += "echo " + shellQuote(line) + "\n"
	}
	if code != 0 {
		content += "exit " + itoa(code) + "\n"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// echoCmdLine prints multi-line output from a batch file: every non-empty
// line becomes an `echo` statement; an empty line becomes `echo.`.
func echoCmdLine(stdout string) string {
	lines := strings.Split(strings.ReplaceAll(stdout, "\r\n", "\n"), "\n")
	var out []string
	for _, line := range lines {
		if line == "" {
			out = append(out, "echo.")
		} else {
			out = append(out, "echo "+line)
		}
	}
	return strings.Join(out, " & ")
}

// shellQuote wraps a line in single quotes so the fake script echoes it
// verbatim (safe because the fixtures contain no single quotes).
func shellQuote(line string) string {
	return "'" + line + "'"
}

func usageFixture() string {
	return `{"ok":true,"command":"usage","data":{"events":3,"tokens_in":24000,"tokens_out":1200,"cache_hit_tokens":18000,"l3_reuses":2,"injected_tokens":9000,"slice_hits":7,"cost_paid_usd":0.42,"cost_no_cache_usd":1.28,"savings_usd":0.86,"savings_rate":0.6719}}`
}

func lookupFixture() string {
	return `{"ok":true,"command":"lookup","data":[
  {"id":"s1","type":"code","scope":"project","score":0.91,"zone":"hit","source_session":"sess-a","content":"alpha"},
  {"id":"s2","type":"prompt","scope":"project","score":0.62,"zone":"grey","source_session":"sess-a","content":"beta"},
  {"id":"s3","type":"code","scope":"project","score":0.31,"zone":"miss","source_session":"sess-b","content":"gamma"}
]}`
}

func TestUsageParsesSummary(t *testing.T) {
	dir := t.TempDir()
	binary := fakeCLI(t, dir, usageFixture(), 0)
	got, err := Usage(context.Background(), binary, dir, "")
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if got.Events != 3 || got.TokensIn != 24000 || got.CacheHitTokens != 18000 {
		t.Errorf("counters = %+v, want events=3 tokens_in=24000 cache_hit_tokens=18000", got)
	}
	if got.SliceHits != 7 || got.L3Reuses != 2 || got.InjectedTokens != 9000 {
		t.Errorf("reuse counters = %+v, want slice_hits=7 l3_reuses=2 injected_tokens=9000", got)
	}
	if got.SavingsUSD != 0.86 || got.SavingsRate != 0.6719 || got.CostPaidUSD != 0.42 {
		t.Errorf("cost fields = %+v, want savings_usd=0.86 savings_rate=0.6719 cost_paid_usd=0.42", got)
	}
}

// TestUsageLegacyKernel: pre-U28 kernels omit slice_hits; the client must
// degrade to zero instead of failing.
func TestUsageLegacyKernel(t *testing.T) {
	legacy := `{"ok":true,"command":"usage","data":{"events":1,"tokens_in":100,"tokens_out":10,"cache_hit_tokens":0,"l3_reuses":0,"injected_tokens":0,"cost_paid_usd":0,"cost_no_cache_usd":0,"savings_usd":0,"savings_rate":0}}`
	dir := t.TempDir()
	got, err := Usage(context.Background(), fakeCLI(t, dir, legacy, 0), dir, "")
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if got.SliceHits != 0 || got.Events != 1 {
		t.Errorf("legacy summary = %+v, want slice_hits=0 events=1", got)
	}
}

func TestUsageMissingBinaryDegrades(t *testing.T) {
	dir := t.TempDir()
	_, err := Usage(context.Background(), filepath.Join(dir, "no-such-semantix"), dir, "")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Usage err = %v, want ErrUnavailable", err)
	}
}

func TestUsageNonZeroExit(t *testing.T) {
	dir := t.TempDir()
	_, err := Usage(context.Background(), fakeCLI(t, dir, "", 2), dir, "")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Usage err = %v, want ErrUnavailable", err)
	}
}

func TestLookupParsesHits(t *testing.T) {
	dir := t.TempDir()
	got, err := Lookup(context.Background(), fakeCLI(t, dir, lookupFixture(), 0), dir, "修复 go 测试", 5, "project")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("hits = %d, want 3", len(got))
	}
	if got[0].ID != "s1" || got[0].Zone != "hit" || got[0].SourceSession != "sess-a" {
		t.Errorf("hit[0] = %+v", got[0])
	}
	if got[2].SourceSession != "sess-b" || got[2].Score != 0.31 {
		t.Errorf("hit[2] = %+v", got[2])
	}
}

// TestLookupEmptyQuery: an empty query is a no-op, not an error.
func TestLookupEmptyQuery(t *testing.T) {
	dir := t.TempDir()
	got, err := Lookup(context.Background(), fakeCLI(t, dir, lookupFixture(), 0), dir, "", 5, "project")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("hits = %d, want 0", len(got))
	}
}

// TestLookupLegacyKernel: pre-U30 kernels omit source_session; rows must
// still parse with empty provenance.
func TestLookupLegacyKernel(t *testing.T) {
	legacy := `{"ok":true,"command":"lookup","data":[{"id":"s1","type":"code","scope":"project","score":0.9,"zone":"hit","content":"alpha"}]}`
	dir := t.TempDir()
	got, err := Lookup(context.Background(), fakeCLI(t, dir, legacy, 0), dir, "q", 5, "project")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if len(got) != 1 || got[0].SourceSession != "" || got[0].Zone != "hit" {
		t.Fatalf("hits = %+v, want 1 legacy row without provenance", got)
	}
}

func TestLookupFailureEnvelope(t *testing.T) {
	bad := `{"ok":false,"command":"lookup","error":{"code":2,"message":"lookup: --query is required"}}`
	dir := t.TempDir()
	_, err := Lookup(context.Background(), fakeCLI(t, dir, bad, 0), dir, "q", 5, "project")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Lookup err = %v, want ErrUnavailable", err)
	}
	if !strings.Contains(err.Error(), "--query is required") {
		t.Fatalf("Lookup err = %q, want the CLI's failure message surfaced", err)
	}
}

// TestUsageFailureEnvelopeOnNonZeroExit: the CLI writes the §4.2 failure
// envelope to stdout before exiting non-zero; the client must surface its
// message instead of the bare exit status.
func TestUsageFailureEnvelopeOnNonZeroExit(t *testing.T) {
	bad := `{"ok":false,"command":"usage","error":{"code":1,"message":"usage: open usage.jsonl: no such file"}}`
	dir := t.TempDir()
	_, err := Usage(context.Background(), fakeCLI(t, dir, bad, 1), dir, filepath.Join(dir, "usage.jsonl"))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Usage err = %v, want ErrUnavailable", err)
	}
	if !strings.Contains(err.Error(), "no such file") {
		t.Fatalf("Usage err = %q, want the failure envelope message surfaced", err)
	}
}

func TestVersionProbesKernel(t *testing.T) {
	dir := t.TempDir()
	okEnvelope := `{"ok":true,"command":"version","data":{"version":"0.3.0"}}`
	if err := Version(context.Background(), fakeCLI(t, dir, okEnvelope, 0), dir); err != nil {
		t.Fatalf("Version: %v", err)
	}
	if err := Version(context.Background(), fakeCLI(t, dir, `{"ok":false,"command":"version","error":{"code":2,"message":"boom"}}`, 0), dir); err == nil {
		t.Fatal("Version err = nil, want failure")
	}
	if _, err := Usage(context.Background(), filepath.Join(dir, "missing"), dir, ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Usage(missing binary) err = %v, want ErrUnavailable", err)
	}
}
