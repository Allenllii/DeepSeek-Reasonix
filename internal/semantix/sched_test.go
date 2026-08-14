package semantix

import "testing"

func c(id, name string, ro bool) ToolCallInfo {
	return ToolCallInfo{CallID: id, Name: name, ReadOnly: ro}
}

func TestSchedReadOnlyParallelWritersSerial(t *testing.T) {
	s := NewScheduler(SchedConfig{})
	plan := s.DecideRound([]ToolCallInfo{
		c("a", "grep", true),
		c("b", "read_file", true),
		c("d", "bash", false),
	})
	if len(plan.ParallelGroups) != 2 {
		t.Fatalf("want 2 groups, got %v", plan.ParallelGroups)
	}
	if plan.ParallelGroups[0][0] != "a" || plan.ParallelGroups[0][1] != "b" {
		t.Fatalf("parallel pair wrong: %v", plan.ParallelGroups)
	}
}

func TestSchedBlacklistNeverParallel(t *testing.T) {
	s := NewScheduler(SchedConfig{})
	plan := s.DecideRound([]ToolCallInfo{
		c("a", "read_file", true),
		c("b", "complete_step", true),
		c("c", "wait", true),
		c("d", "grep", true),
	})
	if len(plan.ParallelGroups) != 4 {
		t.Fatalf("want 4 serial groups, got %v", plan.ParallelGroups)
	}
}

func TestSchedBehaviorGate(t *testing.T) {
	s := NewScheduler(SchedConfig{MinSamples: 3, SuccessFloor: 0.7})
	for i := 0; i < 2; i++ {
		s.Observe("grep", false)
	}
	s.Observe("grep", true)
	plan := s.DecideRound([]ToolCallInfo{
		c("a", "grep", true),
		c("b", "read_file", true),
	})
	// grep success rate 1/3 < 0.7 → serial; read_file unknown → passes gate
	if len(plan.ParallelGroups) != 2 {
		t.Fatalf("unreliable grep must run serial, got %v", plan.ParallelGroups)
	}
}

func TestSchedBehaviorGateRecovers(t *testing.T) {
	s := NewScheduler(SchedConfig{MinSamples: 3, SuccessFloor: 0.5})
	for i := 0; i < 3; i++ {
		s.Observe("grep", false)
	}
	calls := []ToolCallInfo{c("a", "grep", true), c("b", "read_file", true)}
	if len(s.DecideRound(calls).ParallelGroups) != 2 {
		t.Fatal("unreliable grep must be serial first")
	}
	for i := 0; i < 3; i++ {
		s.Observe("grep", true)
	}
	if len(s.DecideRound(calls).ParallelGroups) != 1 {
		t.Fatal("recovered grep must parallelize again")
	}
}

func TestSchedTier(t *testing.T) {
	s := NewScheduler(SchedConfig{})
	if got := s.DecideRound([]ToolCallInfo{c("a", "grep", true)}).Tier; got != "flash" {
		t.Fatalf("want flash, got %s", got)
	}
	if got := s.DecideRound([]ToolCallInfo{c("a", "grep", true), c("b", "bash", false)}).Tier; got != "pro" {
		t.Fatalf("want pro (writer), got %s", got)
	}
	var many []ToolCallInfo
	for i := 0; i < 4; i++ {
		many = append(many, c(string(rune('a'+i)), "grep", true))
	}
	if got := s.DecideRound(many).Tier; got != "pro" {
		t.Fatalf("want pro (complex), got %s", got)
	}
}

func TestSchedMaxParallelSubsplit(t *testing.T) {
	s := NewScheduler(SchedConfig{MaxParallel: 2})
	var calls []ToolCallInfo
	for i := 0; i < 5; i++ {
		calls = append(calls, c(string(rune('a'+i)), "read_file", true))
	}
	plan := s.DecideRound(calls)
	if len(plan.ParallelGroups) != 3 { // 2+2+1
		t.Fatalf("want 3 capped groups, got %v", plan.ParallelGroups)
	}
}
