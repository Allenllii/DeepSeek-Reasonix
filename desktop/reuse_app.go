package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"reasonix/internal/config"
	"reasonix/internal/semantix"
)

// This file is the desktop Reuse panel's data surface (U34, H4b): it
// aggregates the semantix kernel's reuse picture into one Wails view —
// usage summary (`semantix usage --json`), recent lookup hits with source
// sessions (`semantix lookup --json`), and clickable local session
// resolution. It consumes the shared protocol client in internal/semantix,
// the same contract the TUI panel (U33) renders with.
//
// Every kernel interaction is soft (fail-open): a missing binary, empty
// usage log, or bad envelope degrades to an empty view with an error
// string, never a dead settings page.

const (
	// maxSeedQueryRunes bounds the active-turn seed query sent to the
	// kernel's semantic index (a full prompt would drown the match).
	maxSeedQueryRunes = 200
	// maxSourceSessions caps the "recent source sessions" list.
	maxSourceSessions = 6
)

// SemantixReuseRequest asks for the reuse panel aggregate. Query "" seeds
// from the active tab's latest user prompt; Scope "" defaults to "project";
// Limit <= 0 keeps the kernel default (5, capped at 50).
type SemantixReuseRequest struct {
	Query string `json:"query,omitempty"`
	Limit int    `json:"limit,omitempty"`
	Scope string `json:"scope,omitempty"`
}

// SemantixReuseSource is one distinct source session behind the current
// hits, with the local session resolution needed to open it on click.
// ResolvedScope/WorkspaceRoot/SessionPath are empty when the session is not
// available locally (e.g. its workspace was never opened here).
type SemantixReuseSource struct {
	SessionID     string  `json:"sessionId"`
	Hits          int     `json:"hits"`
	BestScore     float64 `json:"bestScore"`
	BestZone      string  `json:"bestZone"`
	ResolvedScope string  `json:"resolvedScope,omitempty"` // "project" | "global"
	WorkspaceRoot string  `json:"workspaceRoot,omitempty"`
	SessionPath   string  `json:"sessionPath,omitempty"`
}

// SemantixReuseView is the panel's aggregate. Enabled mirrors the
// [semantix] config gate; Available is true once the kernel answered the
// usage query. Error carries the first soft-failure message ("" when clean).
type SemantixReuseView struct {
	Enabled   bool                  `json:"enabled"`
	Available bool                  `json:"available"`
	Binary    string                `json:"binary,omitempty"`
	Query     string                `json:"query,omitempty"`
	Scope     string                `json:"scope,omitempty"`
	Usage     semantix.UsageSummary `json:"usage"`
	Hits      []semantix.LookupHit  `json:"hits"`
	Sources   []SemantixReuseSource `json:"sources"`
	Error     string                `json:"error,omitempty"`
}

// SemantixReuse aggregates the kernel reuse picture for the Reuse panel.
// It is a pure read: it never blocks on or mutates any active controller.
// The returned view always carries non-nil Hits/Sources so the JSON contract
// is "[]", never "null", on every empty/degraded path.
func (a *App) SemantixReuse(req SemantixReuseRequest) SemantixReuseView {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	view := SemantixReuseView{
		Scope:   strings.TrimSpace(req.Scope),
		Hits:    []semantix.LookupHit{},
		Sources: []SemantixReuseSource{},
	}
	if view.Scope == "" {
		view.Scope = "project"
	}
	if req.Limit > 0 {
		if req.Limit > 50 {
			req.Limit = 50
		}
	}

	// The kernel resolves its cwd-relative defaults (.semantix/...) against
	// the workspace root, so every subprocess runs with the active tab's
	// project as its working directory (global tabs fall back to the
	// process cwd — no project store, so the kernel simply reports empty).
	tab := a.activeTab()
	root := ""
	if tab != nil {
		root = strings.TrimSpace(tab.WorkspaceRoot)
	}
	cfg := config.SemantixConfig{}
	if root != "" {
		if loaded, err := config.LoadForRootReadOnly(root); err == nil {
			cfg = loaded.Semantix
		}
	} else if loaded, err := config.Load(); err == nil {
		cfg = loaded.Semantix
	}
	view.Enabled = cfg.Enabled
	view.Binary = cfg.Binary

	// Seed the lookup from the request, falling back to the active tab's
	// latest user prompt — the reuse context the user is actually in.
	query := strings.TrimSpace(req.Query)
	if query == "" && tab != nil {
		query = a.lastUserPromptForTab(tab)
	}
	view.Query = truncateRunes(query, maxSeedQueryRunes)

	dir := root
	usageDB := ""
	if dir != "" {
		usageDB = filepath.Join(dir, ".semantix", "usage.jsonl")
	}

	// Availability is "the kernel binary answers", probed independently of
	// any data file: a fresh project without a usage log must render the
	// empty state, not a "kernel broken" banner (the log only appears once
	// a gateway or CLI records events). The summary is read only when the
	// log actually exists.
	if verr := semantix.Version(ctx, cfg.Binary, dir); verr != nil {
		view.Error = verr.Error()
	} else {
		view.Available = true
		if usageDB != "" {
			if fi, statErr := os.Stat(usageDB); statErr == nil && !fi.IsDir() {
				if sum, usageErr := semantix.Usage(ctx, cfg.Binary, dir, usageDB); usageErr == nil {
					view.Usage = sum
				}
			}
		}
	}

	if view.Query != "" {
		hits, herr := semantix.Lookup(ctx, cfg.Binary, dir, view.Query, req.Limit, view.Scope)
		if herr != nil {
			if view.Error == "" {
				view.Error = herr.Error()
			}
		} else {
			view.Hits = hits
			view.Sources = a.aggregateSourceSessions(hits)
		}
	}
	return view
}

// lastUserPromptForTab returns the newest user prompt of the tab's session
// (or "" when the session has no prompts yet / cannot be read). It reuses
// the prompt-history tape so the seed query matches what ↑-recall shows.
// The tape is guarded by promptHistoryMu (the same lock every prompt-history
// accessor holds) — the tab map lock only snapshots the tab fields.
func (a *App) lastUserPromptForTab(tab *WorkspaceTab) string {
	a.mu.RLock()
	dir, sessionPath := tabSessionDir(tab), tab.SessionPath
	a.mu.RUnlock()

	a.promptHistoryMu.Lock()
	tape, err := a.promptHistoryTapeForLocked(dir, sessionPath)
	if err != nil {
		a.promptHistoryMu.Unlock()
		return ""
	}
	res := tape.readOlder("", 1)
	a.promptHistoryMu.Unlock()
	if len(res.Entries) == 0 {
		return ""
	}
	return strings.TrimSpace(res.Entries[0].Text)
}

// aggregateSourceSessions folds hits into distinct source sessions (best
// score first, capped at maxSourceSessions) and resolves each to a local
// session file when one exists.
func (a *App) aggregateSourceSessions(hits []semantix.LookupHit) []SemantixReuseSource {
	byID := map[string]*SemantixReuseSource{}
	var order []string
	for _, h := range hits {
		id := strings.TrimSpace(h.SourceSession)
		if id == "" {
			continue
		}
		src, ok := byID[id]
		if !ok {
			src = &SemantixReuseSource{SessionID: id}
			byID[id] = src
			order = append(order, id)
		}
		src.Hits++
		if h.Score > src.BestScore {
			src.BestScore = h.Score
			src.BestZone = h.Zone
		}
	}
	out := make([]SemantixReuseSource, 0, len(order))
	for _, id := range order {
		src := byID[id]
		if scope, root, path, ok := a.resolveSourceSession(id); ok {
			src.ResolvedScope = scope
			src.WorkspaceRoot = root
			src.SessionPath = path
		}
		out = append(out, *src)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].BestScore > out[j].BestScore })
	if len(out) > maxSourceSessions {
		out = out[:maxSourceSessions]
	}
	return out
}

// resolveSourceSession finds a local session file for a kernel
// source_session id (a session JSONL basename without extension), scanning
// every known session dir. Project sessions win over global ones (a session
// id can exist in both); ok=false when the id maps to nothing local or
// contains path separators (id flows into a file path).
func (a *App) resolveSourceSession(id string) (scope, workspaceRoot, sessionPath string, ok bool) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return "", "", "", false
	}
	type candidate struct {
		scope, root, path string
	}
	var globals []candidate
	for _, dir := range a.knownSessionDirs() {
		valid, _, err := validateSessionPath(dir, filepath.Join(dir, id+".jsonl"))
		if err != nil {
			continue
		}
		if info, err := os.Stat(valid); err != nil || info.IsDir() {
			continue
		}
		root := a.sessionDirWorkspaceRoot(dir)
		if root != "" {
			return "project", root, valid, true
		}
		globals = append(globals, candidate{scope: "global", path: valid})
	}
	if len(globals) > 0 {
		g := globals[0]
		return g.scope, "", g.path, true
	}
	return "", "", "", false
}

// sessionDirWorkspaceRoot maps a known session dir back to its workspace
// root ("" = global), so a resolved source session can be opened with the
// right scope.
func (a *App) sessionDirWorkspaceRoot(dir string) string {
	if sameAbsPath(dir, config.SessionDir()) || sameAbsPath(dir, desktopSessionDir(globalWorkspaceRoot())) {
		return ""
	}
	for _, p := range loadProjectsFile().Projects {
		if sameAbsPath(dir, desktopSessionDir(p.Root)) {
			return p.Root
		}
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, tab := range a.tabs {
		if sameAbsPath(dir, tabSessionDir(tab)) {
			return tab.WorkspaceRoot
		}
	}
	for _, s := range a.detachedSessions {
		if sameAbsPath(dir, tabSessionDir(s)) {
			return s.WorkspaceRoot
		}
	}
	return ""
}

// sameAbsPath reports whether two paths refer to the same directory. Path
// comparison folds case on Windows (drive-letter case and Explorer renames
// vary while the folder is the same), mirroring config.WorkspaceSlug.
func sameAbsPath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return a == b
	}
	aa, bb = filepath.Clean(aa), filepath.Clean(bb)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(aa, bb)
	}
	return aa == bb
}
