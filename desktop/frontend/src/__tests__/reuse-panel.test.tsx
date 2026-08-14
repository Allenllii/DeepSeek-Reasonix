// Run: tsx src/__tests__/reuse-panel.test.tsx

import { JSDOM } from "jsdom";
import { registerHooks } from "node:module";
import React from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { SemantixReuseRequest, SemantixReuseView } from "../lib/types";

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.endsWith(".css")) {
      return nextResolve("./asset-stub-for-tests.ts", { ...context, parentURL: import.meta.url });
    }
    return nextResolve(specifier, context);
  },
});

let failed = 0;
function ok(value: boolean, label: string) {
  if (value) process.stdout.write(`  PASS  ${label}\n`);
  else {
    process.stdout.write(`  FAIL  ${label}\n`);
    failed += 1;
  }
}

const dom = new JSDOM("<!doctype html><html><body><div id=\"root\"></div></body></html>", {
  pretendToBeVisual: true,
  url: "http://localhost/",
});
(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
globalThis.window = dom.window as unknown as Window & typeof globalThis;
globalThis.document = dom.window.document;
Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
globalThis.Node = dom.window.Node;
globalThis.HTMLElement = dom.window.HTMLElement;
Object.defineProperty(globalThis.HTMLElement.prototype, "clientWidth", { configurable: true, get: () => 720 });
globalThis.Event = dom.window.Event;
globalThis.MouseEvent = dom.window.MouseEvent;
globalThis.localStorage = dom.window.localStorage;
globalThis.requestAnimationFrame = dom.window.requestAnimationFrame.bind(dom.window);
globalThis.cancelAnimationFrame = dom.window.cancelAnimationFrame.bind(dom.window);

class TestResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver = TestResizeObserver as unknown as typeof ResizeObserver;

function emptyUsage(): SemantixReuseView["usage"] {
  return { events: 0, tokens_in: 0, tokens_out: 0, cache_hit_tokens: 0, l3_reuses: 0, injected_tokens: 0, slice_hits: 0, cost_paid_usd: 0, cost_no_cache_usd: 0, savings_usd: 0, savings_rate: 0 };
}

const realView: SemantixReuseView = {
  enabled: true,
  available: true,
  query: "修复 go 测试",
  scope: "project",
  usage: {
    events: 3, tokens_in: 24000, tokens_out: 1200, cache_hit_tokens: 18000,
    l3_reuses: 2, injected_tokens: 9000, slice_hits: 7,
    cost_paid_usd: 0.42, cost_no_cache_usd: 1.28, savings_usd: 0.86, savings_rate: 0.6719,
  },
  hits: [
    { id: "s1", type: "code", scope: "project", score: 0.91, zone: "hit", source_session: "sess-a", content: "alpha" },
    { id: "s2", type: "prompt", scope: "project", score: 0.31, zone: "miss", source_session: "sess-b", content: "gamma" },
  ],
  sources: [
    { sessionId: "sess-a", hits: 2, bestScore: 0.91, bestZone: "hit", resolvedScope: "project", workspaceRoot: "D:\\proj", sessionPath: "D:\\proj\\sess-a.jsonl" },
    { sessionId: "sess-b", hits: 1, bestScore: 0.31, bestZone: "miss" },
  ],
};

let currentView: SemantixReuseView = realView;
let openCalls: Array<{ scope: string; workspaceRoot: string; topicId: string; sessionPath?: string }> = [];
// Deferred control: when `deferred` is set, the next call stays pending until
// the returned resolver fires — used to pin the loading/refresh state.
let deferred: { resolve: (v: SemantixReuseView) => void; reject: (e: Error) => void } | null = null;
const semantixReuse = (_req: SemantixReuseRequest): Promise<SemantixReuseView> => {
  if (deferred) return new Promise((resolve, reject) => { deferred = { resolve, reject }; });
  return Promise.resolve(currentView);
};
(window as unknown as { go: unknown }).go = { main: { App: { SemantixReuse: semantixReuse } } };

const [{ LocaleProvider }, { ReusePanel }] = await Promise.all([
  import("../lib/i18n"),
  import("../components/ReusePanel"),
]);

const rootEl = document.getElementById("root");
if (!rootEl) throw new Error("missing root");

// Each phase gets a fresh React root: an unmounted root cannot be re-used,
// and the settings page mounts/unmounts per navigation anyway.
function mountPanel(withOpenTopic: boolean) {
  const host = document.createElement("div");
  rootEl.appendChild(host);
  const r = createRoot(host);
  const render = () => r.render(
    <LocaleProvider>
      <ReusePanel onOpenTopic={withOpenTopic ? (scope, workspaceRoot, topicId, sessionPath) => { openCalls.push({ scope, workspaceRoot, topicId, sessionPath }); } : undefined} />
    </LocaleProvider>,
  );
  return { host, r, render, unmount: () => { r.unmount(); host.remove(); } };
}
// ── real data view ─────────────────────────────────────────────────────────
let mounted = mountPanel(true);
await act(async () => {
  mounted.render();
  await new Promise((resolve) => setTimeout(resolve, 0));
});

// Card values are asserted against the value element so "7" cannot be
// satisfied by a coincidental substring elsewhere in the page.
const cardValues = () => [...rootEl.querySelectorAll(".reuse-panel__card-value")].map((el) => el.textContent ?? "");
ok(cardValues().includes("7") === true && cardValues().includes("2") === true, "slice-hit and L3 reuse counters render");
ok(cardValues().includes("9.0k") === true, "injected tokens render compacted");
ok(cardValues().some((v) => v.includes("0.86")) === true, "savings value renders");
ok(rootEl.textContent?.includes("Savings") === true, "savings card label renders");
ok(rootEl.textContent?.includes("67.2%") === true, "savings rate renders as a percentage");
const bar = rootEl.querySelector<HTMLElement>(".reuse-panel__bar");
const barFill = rootEl.querySelector<HTMLElement>(".reuse-panel__bar-fill");
ok(barFill?.style.width === "67%", "savings bar width matches the savings rate");
ok(bar?.getAttribute("role") === "progressbar" && bar?.getAttribute("aria-valuenow") === "67.2", "savings bar is a progressbar with the exact rate announced");
ok(rootEl.textContent?.includes("Source sessions") === true, "source session section renders");
ok(rootEl.querySelectorAll(".reuse-panel__session").length === 2, "two source sessions render");
const firstSessionButton = rootEl.querySelector<HTMLButtonElement>(".reuse-panel__session-row");
ok(firstSessionButton instanceof dom.window.HTMLButtonElement, "a resolvable source session is a native button");
ok(rootEl.querySelector(".reuse-panel__session-row--unresolved") !== null, "an unresolvable source session is rendered muted");
ok(rootEl.textContent?.includes("sess-a") === true && rootEl.textContent?.includes("sess-b") === true, "source session ids render");
ok(rootEl.querySelectorAll(".reuse-panel__hit").length === 2, "hit rows render");
ok(rootEl.textContent?.includes("修复 go 测试") === true, "the seeded query is disclosed");

await act(async () => {
  firstSessionButton?.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
ok(openCalls.length === 1 && openCalls[0]?.topicId === "sess-a" && openCalls[0]?.scope === "project" && openCalls[0]?.workspaceRoot === "D:\\proj" && openCalls[0]?.sessionPath === "D:\\proj\\sess-a.jsonl", "clicking a source session requests opening that session");
await act(async () => {
  mounted.unmount();
});

// ── soft-degraded view (kernel unavailable) ────────────────────────────────
openCalls = [];
currentView = {
  enabled: true,
  available: false,
  usage: emptyUsage(),
  hits: [],
  sources: [],
  error: "semantix: kernel unavailable: exec: \"semantix\": executable file not found in %PATH%",
};
mounted = mountPanel(false);
await act(async () => {
  mounted.render();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
ok(rootEl.querySelector(".provider-fetch-banner--warn") !== null, "kernel-unavailable state shows a warning banner");
ok(rootEl.textContent?.includes("not answering") === true, "the banner explains the kernel is not answering");
ok(rootEl.querySelectorAll(".reuse-panel__card").length === 0, "no stat cards render while the kernel is unavailable");
ok(rootEl.querySelectorAll(".reuse-panel__session").length === 0, "no source sessions render while the kernel is unavailable");
await act(async () => {
  mounted.unmount();
});

// ── kernel on but nothing recorded yet ─────────────────────────────────────
currentView = { enabled: true, available: true, usage: emptyUsage(), hits: [], sources: [] };
mounted = mountPanel(false);
await act(async () => {
  mounted.render();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
ok(rootEl.querySelector(".reuse-panel__empty") !== null, "an answering kernel with no data renders the empty state");
ok(rootEl.querySelectorAll(".reuse-panel__card").length === 0, "no stat cards render without recorded data");
await act(async () => {
  mounted.unmount();
});

// ── kernel disabled gate badge ─────────────────────────────────────────────
currentView = { enabled: false, available: true, usage: realView.usage, hits: realView.hits, sources: realView.sources };
mounted = mountPanel(false);
await act(async () => {
  mounted.render();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
ok(rootEl.querySelector(".reuse-panel__gate--off") !== null && rootEl.textContent?.includes("Kernel off") === true, "a disabled kernel shows the gate-off badge");
ok(rootEl.querySelectorAll(".reuse-panel__card").length === 4, "data still renders when the kernel answers despite the gate");
await act(async () => {
  mounted.unmount();
});

// ── refresh keeps the panel pinned while loading, then swaps data ──────────
currentView = realView;
mounted = mountPanel(false);
await act(async () => {
  mounted.render();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const refreshButton = rootEl.querySelector<HTMLButtonElement>(".reuse-panel__refresh");
if (!refreshButton) throw new Error("missing Refresh button");
// Arm a pending response BEFORE the click: the mock captures the resolver
// and the load stays in flight until we fire it.
deferred = { resolve: () => {}, reject: () => {} };
await act(async () => {
  refreshButton.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
ok(refreshButton.disabled === true, "refresh is disabled while the next load is in flight");
ok(rootEl.querySelector(".reuse-panel__card") !== null, "the previous data stays visible while loading");
currentView = { ...realView, usage: { ...realView.usage, slice_hits: 11 } };
await act(async () => {
  deferred?.resolve(currentView);
  await new Promise((resolve) => setTimeout(resolve, 0));
});
ok(cardValues().includes("11") === true && refreshButton.disabled === false, "resolving the refresh swaps in the new data");
await act(async () => {
  mounted.unmount();
});

// ── rejected fetch degrades to the warning state ───────────────────────────
deferred = null;
await act(async () => {
  mounted = mountPanel(false);
  mounted.render();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const rejectingButton = rootEl.querySelector<HTMLButtonElement>(".reuse-panel__refresh");
if (!rejectingButton) throw new Error("missing Refresh button");
deferred = { resolve: () => {}, reject: () => {} };
await act(async () => {
  rejectingButton.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
await act(async () => {
  deferred?.reject(new Error("kernel exploded"));
  await new Promise((resolve) => setTimeout(resolve, 0));
});
ok(rootEl.querySelector(".provider-fetch-banner--warn") !== null, "a rejected fetch degrades to the warning banner");
ok(rootEl.querySelectorAll(".reuse-panel__card").length === 0, "a rejected fetch clears the previous data");
await act(async () => {
  mounted.unmount();
});

await act(async () => mounted.unmount());
dom.window.close();
if (failed > 0) process.exit(1);
