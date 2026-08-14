package semantix

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"reasonix/internal/event"
)

func emitTurn(s *HarnessSink, user, text string, tools []toolCallLine) {
	s.Emit(event.Event{Kind: event.TurnStarted})
	s.Emit(event.Event{Kind: event.Reasoning, Text: "thinking…"})
	s.Emit(event.Event{Kind: event.Text, Text: text})
	for _, t := range tools {
		s.Emit(event.Event{Kind: event.ToolDispatch, Tool: event.Tool{ID: t.ID, Name: t.Name, Args: string(t.Arguments)}})
		s.Emit(event.Event{Kind: event.ToolResult, Tool: event.Tool{ID: t.ID, Name: t.Name, Output: "ok: " + t.ID}})
	}
	s.Emit(event.Event{Kind: event.TurnDone})
}

func readLines(t *testing.T, path string) []sessionLine {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()
	var out []sessionLine
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var ln sessionLine
		if err := json.Unmarshal(sc.Bytes(), &ln); err != nil {
			t.Fatalf("bad line %q: %v", sc.Text(), err)
		}
		out = append(out, ln)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan: %v", err)
	}
	return out
}

func TestHarnessSinkWritesKernelJSONL(t *testing.T) {
	dir := t.TempDir()
	s, err := NewHarnessSink(dir, "sess-1", "帮我修复 go 测试")
	if err != nil {
		t.Fatalf("NewHarnessSink: %v", err)
	}
	emitTurn(s, "", "我来看看测试", []toolCallLine{
		{ID: "call_1", Name: "bash", Arguments: json.RawMessage(`{"cmd":"go test"}`)},
	})
	emitTurn(s, "", "再跑一次", nil)
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	lines := readLines(t, filepath.Join(dir, "sess-1.jsonl"))
	if len(lines) != 4 {
		t.Fatalf("want 4 lines, got %d: %+v", len(lines), lines)
	}
	// user line
	if lines[0].Role != "user" || lines[0].Content != "帮我修复 go 测试" {
		t.Errorf("user line: %+v", lines[0])
	}
	// assistant line with tool_calls
	if lines[1].Role != "assistant" || lines[1].Content != "我来看看测试" {
		t.Errorf("assistant line: %+v", lines[1])
	}
	if len(lines[1].ToolCalls) != 1 || lines[1].ToolCalls[0].ID != "call_1" {
		t.Errorf("tool_calls: %+v", lines[1].ToolCalls)
	}
	if string(lines[1].ToolCalls[0].Arguments) != `{"cmd":"go test"}` {
		t.Errorf("arguments: %s", lines[1].ToolCalls[0].Arguments)
	}
	// tool result line carries output
	if lines[2].Type != "tool" || lines[2].Name != "bash" || lines[2].Content != "ok: call_1" {
		t.Errorf("tool line: %+v", lines[2])
	}
	// second turn: user text empty, assistant without tools
	if lines[3].Role != "assistant" || lines[3].Content != "再跑一次" {
		t.Errorf("turn2 assistant: %+v", lines[3])
	}
	if len(lines[3].ToolCalls) != 0 {
		t.Errorf("turn2 tools: %+v", lines[3].ToolCalls)
	}
	// file mode 0600 (POSIX only: Windows cannot represent Unix permission
	// bits, so the mode check runs on CI where the suite is green)
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(filepath.Join(dir, "sess-1.jsonl")); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("mode: %v %v", fi.Mode(), err)
		}
	}
}

func TestHarnessSinkRejectsUnsafeSessionIDs(t *testing.T) {
	for _, id := range []string{"", ".", "..", "/", "a/b", `a\b`, "../x", "x/.."} {
		if _, err := NewHarnessSink(t.TempDir(), id, ""); err == nil {
			t.Errorf("sessionID %q: want error", id)
		}
	}
	for _, id := range []string{"sess-1", "a.b.c", "20260810_001"} {
		s, err := NewHarnessSink(t.TempDir(), id, "")
		if err != nil {
			t.Errorf("sessionID %q: unexpected error %v", id, err)
			continue
		}
		s.Close()
	}
}

func TestHarnessSinkRejectsSymlinkedTarget(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "victim.jsonl")
	if err := os.Symlink(victim, filepath.Join(dir, "sess-1.jsonl")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := NewHarnessSink(dir, "sess-1", ""); err == nil {
		t.Fatal("want error for symlinked target")
	}
}

func TestHarnessSinkSkipsReasoning(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewHarnessSink(dir, "sess-2", "")
	s.Emit(event.Event{Kind: event.TurnStarted})
	s.Emit(event.Event{Kind: event.Reasoning, Text: "hidden"})
	s.Emit(event.Event{Kind: event.Text, Text: "可见"})
	s.Emit(event.Event{Kind: event.TurnDone})
	s.Close()
	lines := readLines(t, filepath.Join(dir, "sess-2.jsonl"))
	if len(lines) != 1 || lines[0].Content != "可见" {
		t.Fatalf("want single assistant line, got %+v", lines)
	}
}
