package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"reasonix/internal/config"
	"reasonix/internal/semantix"
)

// fakeSemantixCLI writes a tiny `semantix` stand-in that answers the
// `version`, `usage`, and `lookup` subcommands with the given stdout
// fixtures (per platform, so the real exec path is exercised without the
// kernel binary installed).
func fakeSemantixCLI(t *testing.T, dir string, outputs map[string]string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		path := filepath.Join(dir, "semantix.cmd")
		var sb strings.Builder
		sb.WriteString("@echo off\r\n")
		sb.WriteString(`if "%1"=="version" (` + "\r\n")
		appendEchoLinesWindows(&sb, outputs["version"])
		sb.WriteString(") else if \"%1\"==\"usage\" (\r\n")
		appendEchoLinesWindows(&sb, outputs["usage"])
		sb.WriteString(") else (\r\n")
		appendEchoLinesWindows(&sb, outputs["lookup"])
		sb.WriteString(")\r\n")
		if err := os.WriteFile(path, []byte(sb.String()), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := filepath.Join(dir, "semantix")
	var sb strings.Builder
	sb.WriteString("#!/bin/sh\n")
	sb.WriteString(`if [ "$1" = "version" ]; then` + "\n")
	appendEchoLinesShell(&sb, outputs["version"])
	sb.WriteString(`elif [ "$1" = "usage" ]; then` + "\n")
	appendEchoLinesShell(&sb, outputs["usage"])
	sb.WriteString("else\n")
	appendEchoLinesShell(&sb, outputs["lookup"])
	sb.WriteString("fi\n")
	if err := os.WriteFile(path, []byte(sb.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func appendEchoLinesShell(sb *strings.Builder, stdout string) {
	for _, line := range strings.Split(stdout, "\n") {
		sb.WriteString("echo '" + line + "'\n")
	}
}

func appendEchoLinesWindows(sb *strings.Builder, stdout string) {
	for _, line := range strings.Split(strings.ReplaceAll(stdout, "\r\n", "\n"), "\n") {
		if line == "" {
			sb.WriteString("echo.\r\n")
		} else {
			sb.WriteString("echo " + line + "\r\n")
		}
	}
}

const (
	reuseVersionFixture = `{"ok":true,"command":"version","data":{"version":"0.3.0"}}`
	reuseUsageFixture   = `{"ok":true,"command":"usage","data":{"events":3,"tokens_in":24000,"tokens_out":1200,"cache_hit_tokens":18000,"l3_reuses":2,"injected_tokens":9000,"slice_hits":7,"cost_paid_usd":0.42,"cost_no_cache_usd":1.28,"savings_usd":0.86,"savings_rate":0.6719}}`
	reuseLookupFixture  = `{"ok":true,"command":"lookup","data":[
  {"id":"s1","type":"code","scope":"project","score":0.91,"zone":"hit","source_session":"sess-a","content":"alpha"},
  {"id":"s2","type":"prompt","scope":"project","score":0.62,"zone":"grey","source_session":"sess-a","content":"beta"},
  {"id":"s3","type":"code","scope":"project","score":0.31,"zone":"miss","source_session":"sess-b","content":"gamma"}
]}`
)

// reuseFixtures returns the standard fake-CLI outputs map.
func reuseFixtures() map[string]string {
	return map[string]string{
		"version": reuseVersionFixture,
		"usage":   reuseUsageFixture,
		"lookup":  reuseLookupFixture,
	}
}

// TestSemantixReuseAggregates verifies the full binding: config gate, usage
// summary, lookup hits, source-session aggregation, and local resolution of
// a session file inside the tab's project session dir.
func TestSemantixReuseAggregates(t *testing.T) {
	state := t.TempDir()
	t.Setenv("REASONIX_STATE_HOME", state)
	root := t.TempDir()
	bin := fakeSemantixCLI(t, root, reuseFixtures())
	toml := "[semantix]\n" +
		"enabled = true\n" +
		"binary = \"" + strings.ReplaceAll(bin, `\`, `\\`) + "\"\n"
	if err := os.WriteFile(filepath.Join(root, "reasonix.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}

	// The fake tab's session dir is derived from the (isolated) state home:
	// drop sess-a's transcript there so the source session resolves locally.
	sessDir := config.ProjectSessionDir(root)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sessPath := filepath.Join(sessDir, "sess-a.jsonl")
	if err := os.WriteFile(sessPath, []byte("{\"role\":\"user\",\"content\":\"修复 go 测试\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The usage summary is only read once the log exists.
	usageLog := filepath.Join(root, ".semantix", "usage.jsonl")
	if err := os.MkdirAll(filepath.Dir(usageLog), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(usageLog, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := &App{
		tabs:        map[string]*WorkspaceTab{"t1": {WorkspaceRoot: root, SessionPath: "sess-a.jsonl", TopicID: "topic-x"}},
		activeTabID: "t1",
	}
	view := a.SemantixReuse(SemantixReuseRequest{Query: "修复 go 测试", Limit: 5, Scope: "project"})

	if !view.Enabled {
		t.Errorf("Enabled = false, want true ([semantix] enabled in project toml)")
	}
	if !view.Available {
		t.Errorf("Available = false, want true (kernel answered)")
	}
	if view.Error != "" {
		t.Errorf("Error = %q, want empty", view.Error)
	}
	if view.Query != "修复 go 测试" {
		t.Errorf("Query = %q", view.Query)
	}
	if view.Usage.SliceHits != 7 || view.Usage.SavingsUSD != 0.86 || view.Usage.SavingsRate != 0.6719 {
		t.Errorf("Usage = %+v, want slice_hits=7 savings=0.86 rate=0.6719", view.Usage)
	}
	if len(view.Hits) != 3 {
		t.Fatalf("Hits = %d, want 3", len(view.Hits))
	}
	if len(view.Sources) != 2 {
		t.Fatalf("Sources = %d, want 2 (sess-a, sess-b)", len(view.Sources))
	}
	if view.Sources[0].SessionID != "sess-a" || view.Sources[0].Hits != 2 || view.Sources[0].BestZone != "hit" {
		t.Errorf("Sources[0] = %+v, want sess-a with 2 hits zone hit", view.Sources[0])
	}
	if view.Sources[0].ResolvedScope != "project" || view.Sources[0].WorkspaceRoot != root ||
		view.Sources[0].SessionPath != sessPath {
		t.Errorf("Sources[0] not resolved locally: %+v", view.Sources[0])
	}
	if view.Sources[1].SessionID != "sess-b" || view.Sources[1].ResolvedScope != "" || view.Sources[1].SessionPath != "" {
		t.Errorf("Sources[1] = %+v, want unresolved sess-b", view.Sources[1])
	}
}

// TestSemantixReuseSeedsQueryFromTab verifies the active tab's latest user
// prompt becomes the lookup query when the request carries none.
func TestSemantixReuseSeedsQueryFromTab(t *testing.T) {
	state := t.TempDir()
	t.Setenv("REASONIX_STATE_HOME", state)
	root := t.TempDir()
	bin := fakeSemantixCLI(t, root, reuseFixtures())
	toml := "[semantix]\n" +
		"enabled = true\n" +
		"binary = \"" + strings.ReplaceAll(bin, `\`, `\\`) + "\"\n"
	if err := os.WriteFile(filepath.Join(root, "reasonix.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	sessDir := config.ProjectSessionDir(root)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessDir, "sess-a.jsonl"), []byte("{\"role\":\"user\",\"content\":\"最近一次的任务\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := &App{
		tabs:        map[string]*WorkspaceTab{"t1": {WorkspaceRoot: root, SessionPath: "sess-a.jsonl"}},
		activeTabID: "t1",
	}
	view := a.SemantixReuse(SemantixReuseRequest{})
	if view.Query != "最近一次的任务" {
		t.Fatalf("Query = %q, want the tab's last user prompt", view.Query)
	}
	if len(view.Hits) != 3 || len(view.Sources) != 2 {
		t.Fatalf("Hits = %d Sources = %d, want 3/2 (lookup ran with seeded query)", len(view.Hits), len(view.Sources))
	}
}

// TestSemantixReuseSoftDegrades: a missing kernel binary must degrade to an
// empty view with an error, never fail the binding.
func TestSemantixReuseSoftDegrades(t *testing.T) {
	state := t.TempDir()
	t.Setenv("REASONIX_STATE_HOME", state)
	root := t.TempDir()
	toml := "[semantix]\n" +
		"enabled = true\n" +
		"binary = \"" + strings.ReplaceAll(filepath.Join(root, "no-such-semantix"), `\`, `\\`) + "\"\n"
	if err := os.WriteFile(filepath.Join(root, "reasonix.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{tabs: map[string]*WorkspaceTab{"t1": {WorkspaceRoot: root}}, activeTabID: "t1"}
	view := a.SemantixReuse(SemantixReuseRequest{})
	if !view.Enabled {
		t.Errorf("Enabled = false, want true")
	}
	if view.Available {
		t.Errorf("Available = true, want false (binary missing)")
	}
	if view.Error == "" {
		t.Errorf("Error = empty, want soft failure message")
	}
	if len(view.Hits) != 0 || len(view.Sources) != 0 {
		t.Errorf("Hits/Sources must be empty on soft degrade, got %d/%d", len(view.Hits), len(view.Sources))
	}
}

// TestSemantixReuseDisabled: [semantix] disabled still answers the panel
// (the panel shows the gate state; the protocol client works regardless).
func TestSemantixReuseDisabled(t *testing.T) {
	state := t.TempDir()
	t.Setenv("REASONIX_STATE_HOME", state)
	root := t.TempDir()
	bin := fakeSemantixCLI(t, root, reuseFixtures())
	toml := "[semantix]\n" +
		"enabled = false\n" +
		"binary = \"" + strings.ReplaceAll(bin, `\`, `\\`) + "\"\n"
	if err := os.WriteFile(filepath.Join(root, "reasonix.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	usageLog := filepath.Join(root, ".semantix", "usage.jsonl")
	if err := os.MkdirAll(filepath.Dir(usageLog), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(usageLog, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{tabs: map[string]*WorkspaceTab{"t1": {WorkspaceRoot: root}}, activeTabID: "t1"}
	view := a.SemantixReuse(SemantixReuseRequest{})
	if view.Enabled {
		t.Errorf("Enabled = true, want false")
	}
	if !view.Available || view.Usage.Events != 3 {
		t.Errorf("Available = %v Usage = %+v, want kernel still answering", view.Available, view.Usage)
	}
}

// TestSemantixReuseMissingUsageLogIsEmptyNotError: a healthy kernel with no
// usage log yet (fresh project, nothing recorded) must report available with
// a zero summary — the frontend renders the empty state, not a "kernel not
// answering" banner.
func TestSemantixReuseMissingUsageLogIsEmptyNotError(t *testing.T) {
	state := t.TempDir()
	t.Setenv("REASONIX_STATE_HOME", state)
	root := t.TempDir()
	bin := fakeSemantixCLI(t, root, reuseFixtures())
	toml := "[semantix]\n" +
		"enabled = true\n" +
		"binary = \"" + strings.ReplaceAll(bin, `\`, `\\`) + "\"\n"
	if err := os.WriteFile(filepath.Join(root, "reasonix.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{tabs: map[string]*WorkspaceTab{"t1": {WorkspaceRoot: root}}, activeTabID: "t1"}
	view := a.SemantixReuse(SemantixReuseRequest{})
	if !view.Available {
		t.Errorf("Available = false, want true (kernel answered the version probe)")
	}
	if view.Error != "" {
		t.Errorf("Error = %q, want empty (missing log is not a kernel failure)", view.Error)
	}
	if view.Usage.Events != 0 || view.Usage.SliceHits != 0 {
		t.Errorf("Usage = %+v, want zero summary without a usage log", view.Usage)
	}
	if view.Hits == nil || view.Sources == nil {
		t.Fatalf("Hits/Sources must be non-nil (JSON [] not null), got %v/%v", view.Hits, view.Sources)
	}
}

// TestResolveSourceSessionRejectsSeparators: a source_session id flows into
// a file path, so separator/dot ids must never resolve.
func TestResolveSourceSessionRejectsSeparators(t *testing.T) {
	a := &App{}
	for _, id := range []string{"", ".", "..", "a/b", `a\b`, "sess.jsonl/../../x"} {
		if scope, root, path, ok := a.resolveSourceSession(id); ok {
			t.Errorf("resolveSourceSession(%q) = ok with %q/%q/%q, want rejected", id, scope, root, path)
		}
	}
}

// TestAggregateSourceSessionsFoldsHits: hits fold into distinct sessions,
// best score first, with the count and best zone per session.
func TestAggregateSourceSessionsFoldsHits(t *testing.T) {
	state := t.TempDir()
	t.Setenv("REASONIX_STATE_HOME", state)
	root := t.TempDir()
	a := &App{tabs: map[string]*WorkspaceTab{"t1": {WorkspaceRoot: root}}, activeTabID: "t1"}
	// sess-a resolves to the tab's project session dir (created below);
	// sess-b has no transcript and stays unresolved.
	sessDir := config.ProjectSessionDir(root)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessDir, "sess-a.jsonl"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lookupHits := []semantix.LookupHit{
		{ID: "s1", Score: 0.3, Zone: "miss", SourceSession: "sess-a"},
		{ID: "s2", Score: 0.9, Zone: "hit", SourceSession: "sess-b"},
		{ID: "s3", Score: 0.8, Zone: "hit", SourceSession: "sess-a"},
		{ID: "s4", Score: 0.5, Zone: "grey", SourceSession: ""},
	}
	sources := a.aggregateSourceSessions(lookupHits)
	if len(sources) != 2 {
		t.Fatalf("Sources = %d, want 2 (empty provenance skipped)", len(sources))
	}
	if sources[0].SessionID != "sess-b" || sources[0].BestScore != 0.9 || sources[0].Hits != 1 {
		t.Errorf("Sources[0] = %+v, want sess-b bestScore=0.9", sources[0])
	}
	if sources[1].SessionID != "sess-a" || sources[1].Hits != 2 || sources[1].BestZone != "hit" {
		t.Errorf("Sources[1] = %+v, want sess-a hits=2 zone=hit", sources[1])
	}
	if sources[1].ResolvedScope != "project" || sources[1].SessionPath == "" {
		t.Errorf("Sources[1] = %+v, want resolved to project session", sources[1])
	}
	if sources[0].ResolvedScope != "" || sources[0].SessionPath != "" {
		t.Errorf("Sources[0] = %+v, want unresolved (no transcript)", sources[0])
	}
}
