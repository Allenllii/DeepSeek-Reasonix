package semantix

import (
	"encoding/json"
	"strings"
)

// LookupHit is one structured hit of `semantix lookup --json`. Unknown or
// missing fields are tolerated: the kernel CLI grows over time (U30 adds
// source_session) and a field this fork does not know must never break the
// panel.
type LookupHit struct {
	ID            string  `json:"id"`
	Type          string  `json:"type"`
	Scope         string  `json:"scope"`
	Score         float64 `json:"score"`
	Zone          string  `json:"zone"`
	SourceSession string  `json:"source_session"`
}

// ReuseSummary is the per-turn reuse panel payload (U33/H4a): what this turn
// found in the kernel slice store and what it cost to reuse. A zero value
// (kernel unavailable, no hits) hides the panel — zero noise.
type ReuseSummary struct {
	// Hits is the number of matched slices the kernel lookup returned.
	Hits int `json:"hits"`
	// SavingsUSD is this turn's share of the kernel-reported cumulative
	// cost savings (delta between the last two usage snapshots). Zero when
	// no usage log exists yet (no gateway in the loop / kernel down).
	SavingsUSD float64 `json:"savings_usd,omitempty"`
	// Sources lists the top source sessions the hits came from, most
	// frequent first, at most 3. Empty when the kernel does not expose
	// source_session (soft degrade — the panel drops the 🗂 segment).
	Sources []string `json:"sources,omitempty"`
}

// Line renders the compact one-line notice text for non-panel sinks
// (run_output, desktop notice list). The TUI renders a richer panel from the
// structured JSON instead.
func (s ReuseSummary) Line() string {
	if s.Hits <= 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("📦 ")
	b.WriteString(itoa(s.Hits))
	b.WriteString(" slice")
	if s.Hits > 1 {
		b.WriteString("s")
	}
	if s.SavingsUSD > 0 {
		b.WriteString(" · 💰 $")
		b.WriteString(formatUSD(s.SavingsUSD))
		b.WriteString(" saved")
	}
	if len(s.Sources) > 0 {
		b.WriteString(" · 🗂 from: ")
		b.WriteString(strings.Join(s.Sources, ", "))
	}
	return b.String()
}

// lookupEnvelope mirrors the kernel CLI's unified JSON envelope for the
// lookup command. Only the fields this panel needs are decoded.
type lookupEnvelope struct {
	OK   bool `json:"ok"`
	Data []struct {
		ID            string  `json:"id"`
		Type          string  `json:"type"`
		Scope         string  `json:"scope"`
		Score         float64 `json:"score"`
		Zone          string  `json:"zone"`
		SourceSession string  `json:"source_session"`
	} `json:"data"`
}

// usageEnvelope mirrors the kernel CLI's unified JSON envelope for the usage
// command; only savings_usd is decoded.
type usageEnvelope struct {
	OK   bool `json:"ok"`
	Data struct {
		SavingsUSD float64 `json:"savings_usd"`
	} `json:"data"`
}

// parseLookupEnvelope decodes `semantix lookup --json` stdout into hits.
// Returns nil on malformed or non-ok output (soft degrade).
func parseLookupEnvelope(out string) []LookupHit {
	if out == "" {
		return nil
	}
	var env lookupEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil || !env.OK {
		return nil
	}
	hits := make([]LookupHit, 0, len(env.Data))
	for _, d := range env.Data {
		hits = append(hits, LookupHit{
			ID: d.ID, Type: d.Type, Scope: d.Scope,
			Score: d.Score, Zone: d.Zone, SourceSession: d.SourceSession,
		})
	}
	return hits
}

// parseUsageSavings decodes `semantix usage --json` stdout into the
// cumulative savings in USD; 0 on malformed or non-ok output (soft degrade).
func parseUsageSavings(out string) float64 {
	if out == "" {
		return 0
	}
	var env usageEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil || !env.OK {
		return 0
	}
	return env.Data.SavingsUSD
}

// topSources returns the top-3 source sessions by hit frequency, most
// frequent first. Sessions with an empty id are skipped.
func topSources(hits []LookupHit) []string {
	order := make([]string, 0, 3)
	counts := make(map[string]int, 3)
	for _, h := range hits {
		s := strings.TrimSpace(h.SourceSession)
		if s == "" {
			continue
		}
		if counts[s] == 0 {
			order = append(order, s)
		}
		counts[s]++
	}
	sortBy := func(i, j int) bool { return counts[order[i]] > counts[order[j]] }
	// insertion sort: n ≤ 50 hits, at most 3 kept — overkill-free.
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && sortBy(j, j-1); j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	if len(order) > 3 {
		order = order[:3]
	}
	return order
}

// formatUSD renders a USD amount without a fixed trailing zero tail
// (0.0042 → "0.0042", 0.12 → "0.12").
func formatUSD(v float64) string {
	s := strings.TrimRight(strings.TrimRight(formatFloat(v), "0"), ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

// formatFloat is a tiny dtoa-free float formatter good enough for display.
func formatFloat(v float64) string {
	// 4 significant decimals: savings deltas are sub-cent in practice.
	mult := 1.0
	neg := false
	if v < 0 {
		neg = true
		v = -v
	}
	for i := 0; i < 4; i++ {
		mult *= 10
	}
	n := int64(v*mult + 0.5)
	intPart := n / 10000
	fracPart := n % 10000
	out := itoa64(intPart)
	if fracPart > 0 {
		frac := itoa64(fracPart)
		for len(frac) < 4 {
			frac = "0" + frac
		}
		out += "." + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
