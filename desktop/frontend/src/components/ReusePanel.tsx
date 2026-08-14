// ReusePanel renders the "reuse" settings page: the semantix kernel's
// cross-session reuse picture (U34, H4b). It consumes one aggregate from
// the Go backend (App.SemantixReuse, desktop/reuse_app.go) which itself
// wraps the shared semantix protocol client (internal/semantix) — the same
// contract the TUI panel (U33) renders with. The panel shows:
//   - reuse stat cards (slice hits, L3 reuses, savings with a bar)
//   - the recent source sessions behind the current hits (clickable, opens
//     the session locally when it exists)
//   - the top hit rows with their zone verdicts
// Every kernel failure degrades softly: no binary, no data, or a broken
// envelope render an empty state with a hint, never a dead page.
// Styles live in ReusePanel.css, loaded on demand with this chunk.
import { useCallback, useEffect, useRef, useState } from "react";
import { Coins, Layers, PackageOpen, RefreshCw, Sparkles } from "lucide-react";
import { useI18n } from "../lib/i18n";
import { app } from "../lib/bridge";
import type { ReuseSourceSession, SemantixReuseView } from "../lib/types";
import { formatMoneyAmount } from "../lib/money";
import "./ReusePanel.css";

const REUSE_TRANSLATIONS = {
  en: {
    "reuse.title": "Reuse",
    "reuse.subtitle": "Cross-session memory kernel reuse",
    "reuse.refresh": "Refresh",
    "reuse.enabled": "Kernel on",
    "reuse.disabled": "Kernel off",
    "reuse.notAvailable": "The semantix kernel is not answering (is `semantix` installed and enabled in reasonix.toml?).",
    "reuse.error": "Kernel unavailable",
    "reuse.empty": "No reuse data yet. Run a few sessions with the semantix kernel enabled to see hits, savings, and source sessions here.",
    "reuse.query": "Query",
    "reuse.seedHint": "Hits are matched against the active tab's latest prompt.",
    "reuse.sliceHits": "Slice hits",
    "reuse.sliceHitsHint": "Slices injected from previous sessions",
    "reuse.l3Reuses": "L3 reuses",
    "reuse.l3ReusesHint": "Cached-result reuses across sessions",
    "reuse.injectedTokens": "Injected tokens",
    "reuse.cacheHitTokens": "Cache-hit tokens",
    "reuse.savings": "Savings",
    "reuse.savingsRate": "Savings rate",
    "reuse.savingsBarHint": "Share of cost avoided by prefix-cache and cross-session reuse",
    "reuse.events": "events",
    "reuse.sourceSessions": "Source sessions",
    "reuse.sourceSessionsHint": "Recent sessions that produced the hits above — click to open",
    "reuse.unresolved": "Not available locally",
    "reuse.hits": "Hits",
    "reuse.hitsHint": "Top matches for the current context",
    "reuse.noHits": "No hits for this query yet.",
    "reuse.zone.hit": "clear hit",
    "reuse.zone.grey": "verify before reuse",
    "reuse.zone.miss": "miss",
    "reuse.from": "from",
    "reuse.noUsage": "No usage recorded yet.",
    "reuse.hitsCount": "hits",
  },
  zh: {
    "reuse.title": "复用",
    "reuse.subtitle": "跨会话记忆内核复用",
    "reuse.refresh": "刷新",
    "reuse.enabled": "内核已开启",
    "reuse.disabled": "内核未开启",
    "reuse.notAvailable": "semantix 内核没有响应（reasonix.toml 中是否已启用 [semantix] 且 semantix 已安装？）。",
    "reuse.error": "内核不可用",
    "reuse.empty": "暂无复用数据。开启 semantix 内核运行几个会话后，这里会显示命中、节省与来源会话。",
    "reuse.query": "查询",
    "reuse.seedHint": "命中基于当前标签页最近的用户输入进行匹配。",
    "reuse.sliceHits": "命中切片",
    "reuse.sliceHitsHint": "来自历史会话并注入的切片数量",
    "reuse.l3Reuses": "L3 复用",
    "reuse.l3ReusesHint": "跨会话的结果缓存复用次数",
    "reuse.injectedTokens": "注入 Tokens",
    "reuse.cacheHitTokens": "缓存命中 Tokens",
    "reuse.savings": "节省成本",
    "reuse.savingsRate": "节省率",
    "reuse.savingsBarHint": "前缀缓存与跨会话复用避免的成本占比",
    "reuse.events": "个事件",
    "reuse.sourceSessions": "来源会话",
    "reuse.sourceSessionsHint": "产生上述命中的最近会话 — 点击打开",
    "reuse.unresolved": "本地不可用",
    "reuse.hits": "命中",
    "reuse.hitsHint": "当前上下文的最佳匹配",
    "reuse.noHits": "该查询暂无命中。",
    "reuse.zone.hit": "清晰命中",
    "reuse.zone.grey": "复用前请验证",
    "reuse.zone.miss": "未命中",
    "reuse.from": "来自",
    "reuse.noUsage": "暂无用量记录。",
    "reuse.hitsCount": "次命中",
  },
  "zh-TW": {
    "reuse.title": "重用",
    "reuse.subtitle": "跨工作階段記憶核心重用",
    "reuse.refresh": "重新整理",
    "reuse.enabled": "核心已開啟",
    "reuse.disabled": "核心未開啟",
    "reuse.notAvailable": "semantix 核心沒有回應（reasonix.toml 中是否已啟用 [semantix] 且 semantix 已安裝？）。",
    "reuse.error": "核心不可用",
    "reuse.empty": "暫無重用資料。啟用 semantix 核心執行幾個工作階段後，這裡會顯示命中、節省與來源工作階段。",
    "reuse.query": "查詢",
    "reuse.seedHint": "命中會對應目前索引標籤最近的使用者輸入進行比對。",
    "reuse.sliceHits": "命中切片",
    "reuse.sliceHitsHint": "來自歷史工作階段並注入的切片數量",
    "reuse.l3Reuses": "L3 重用",
    "reuse.l3ReusesHint": "跨工作階段的結果快取重用次數",
    "reuse.injectedTokens": "注入 Tokens",
    "reuse.cacheHitTokens": "快取命中 Tokens",
    "reuse.savings": "節省成本",
    "reuse.savingsRate": "節省率",
    "reuse.savingsBarHint": "前綴快取與跨工作階段重用避免的成本佔比",
    "reuse.events": "個事件",
    "reuse.sourceSessions": "來源工作階段",
    "reuse.sourceSessionsHint": "產生上述命中的最近工作階段 — 點擊開啟",
    "reuse.unresolved": "本機不可用",
    "reuse.hits": "命中",
    "reuse.hitsHint": "目前上下文的最佳比對",
    "reuse.noHits": "此查詢暫無命中。",
    "reuse.zone.hit": "清晰命中",
    "reuse.zone.grey": "重用前請驗證",
    "reuse.zone.miss": "未命中",
    "reuse.from": "來自",
    "reuse.noUsage": "暫無用量記錄。",
    "reuse.hitsCount": "次命中",
  },
} as const;

type ReuseKey = keyof typeof REUSE_TRANSLATIONS.en;
type ReuseTranslator = (key: ReuseKey) => string;

export function ReusePanel({
  onOpenTopic,
}: {
  // Mirrors HeartbeatPanel/ProjectTree: scope, workspaceRoot, topicId,
  // sessionPath — opening a source session navigates to its transcript.
  onOpenTopic?: (scope: string, workspaceRoot: string, topicId: string, sessionPath?: string) => void;
}) {
  const { locale } = useI18n();
  const t = useCallback<ReuseTranslator>((key) => REUSE_TRANSLATIONS[locale][key], [locale]);
  const [view, setView] = useState<SemantixReuseView | null>(null);
  const [loading, setLoading] = useState(true);
  const generationRef = useRef(0);

  const load = useCallback(async () => {
    const generation = ++generationRef.current;
    setLoading(true);
    try {
      const res = await app.SemantixReuse({});
      if (generationRef.current !== generation) return; // stale response
      setView(res);
    } catch (e) {
      if (generationRef.current !== generation) return;
      setView({
        enabled: false,
        available: false,
        usage: { events: 0, tokens_in: 0, tokens_out: 0, cache_hit_tokens: 0, l3_reuses: 0, injected_tokens: 0, slice_hits: 0, cost_paid_usd: 0, cost_no_cache_usd: 0, savings_usd: 0, savings_rate: 0 },
        hits: [],
        sources: [],
        error: e instanceof Error ? e.message : String(e),
      });
    } finally {
      if (generationRef.current === generation) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  // A data-less kernel still answers (available): only show the empty
  // state when the kernel answered but nothing has been recorded.
  const hasData = view ? view.usage.events > 0 || view.hits.length > 0 : false;
  const savingsRate = view ? clamp01(view.usage.savings_rate) : 0;

  return (
    <div className="reuse-panel">
      <div className="reuse-panel__toolbar">
        <div className="reuse-panel__intro">
          <div className="reuse-panel__title">
            {t("reuse.title")}
            {view && (
              <span className={`reuse-panel__gate reuse-panel__gate--${view.enabled ? "on" : "off"}`}>
                {view.enabled ? t("reuse.enabled") : t("reuse.disabled")}
              </span>
            )}
          </div>
          <div className="reuse-panel__subtitle">{t("reuse.subtitle")}</div>
        </div>
        <button type="button" className="reuse-panel__refresh" onClick={() => { void load(); }} disabled={loading} aria-label={t("reuse.refresh")}>
          <RefreshCw size={14} strokeWidth={2} aria-hidden="true" />
          {t("reuse.refresh")}
        </button>
      </div>

      {loading && !view && <div className="usage-stats__loading">{t("reuse.query")}…</div>}

      {view && !view.available && (
        <div className="provider-fetch-banner provider-fetch-banner--warn">
          <span className="reuse-panel__banner-label">{t("reuse.notAvailable")}</span>
          {view.error && <span className="reuse-panel__banner-detail">{view.error}</span>}
        </div>
      )}
      {view && view.available && !hasData && <div className="reuse-panel__empty">{t("reuse.empty")}</div>}
      {view && view.available && hasData && (
        <>
          <StatCards view={view} t={t} />
          <SavingsBar rate={savingsRate} t={t} />
          <SourceSessions sources={view.sources} t={t} onOpenTopic={onOpenTopic} />
          <HitList hits={view.hits} t={t} />
          {view.query && <div className="reuse-panel__foot">{t("reuse.query")}: {view.query}</div>}
        </>
      )}
    </div>
  );
}

// ── Stat cards ────────────────────────────────────────────────────────────

function StatCards({ view, t }: { view: SemantixReuseView; t: ReuseTranslator }) {
  const u = view.usage;
  const cards: Array<{ icon: typeof Layers; label: string; value: string; hint?: string; dash?: boolean }> = [
    { icon: PackageOpen, label: t("reuse.sliceHits"), value: String(u.slice_hits), hint: t("reuse.sliceHitsHint") },
    { icon: Layers, label: t("reuse.l3Reuses"), value: String(u.l3_reuses), hint: t("reuse.l3ReusesHint") },
    { icon: Sparkles, label: t("reuse.injectedTokens"), value: compactCount(u.injected_tokens), hint: t("reuse.injectedTokens") },
    { icon: Coins, label: t("reuse.savings"), value: formatMoneyAmount(String(u.savings_usd), "USD"), hint: t("reuse.savings") },
  ];
  return (
    <div className="reuse-panel__cards">
      {cards.map((c) => (
        <div className="reuse-panel__card" key={c.label} title={c.hint}>
          <div className="reuse-panel__card-head">
            <c.icon className="reuse-panel__card-icon" size={14} strokeWidth={2} aria-hidden="true" />
            <span className="reuse-panel__card-label">{c.label}</span>
          </div>
          <div className="reuse-panel__card-value">{c.value}</div>
        </div>
      ))}
    </div>
  );
}

// ── Savings bar ───────────────────────────────────────────────────────────

// SavingsBar renders the savings rate as a horizontal bar: the filled share
// is the rate (0..1), the label carries the exact percentage. All colours
// come from theme tokens so theme packs adapt automatically.
function SavingsBar({ rate, t }: { rate: number; t: ReuseTranslator }) {
  const pct = Math.round(rate * 1000) / 10;
  return (
    <section className="reuse-panel__section">
      <div className="reuse-panel__section-head">
        <h3 className="reuse-panel__section-title">{t("reuse.savingsRate")}</h3>
        <span className="reuse-panel__section-value">{pct}%</span>
      </div>
      <div className="reuse-panel__bar" role="img" aria-label={`${t("reuse.savingsRate")}: ${pct}%`} title={t("reuse.savingsBarHint")}>
        <div className="reuse-panel__bar-fill" style={{ width: `${Math.round(rate * 100)}%` }} />
      </div>
      <div className="reuse-panel__bar-scale">
        <span>0%</span>
        <span>50%</span>
        <span>100%</span>
      </div>
    </section>
  );
}

// ── Source sessions ───────────────────────────────────────────────────────

function SourceSessions({ sources, t, onOpenTopic }: { sources: ReuseSourceSession[]; t: ReuseTranslator; onOpenTopic?: ReusePanelPropsOnOpen }) {
  if (sources.length === 0) return null;
  return (
    <section className="reuse-panel__section">
      <div className="reuse-panel__section-head">
        <h3 className="reuse-panel__section-title">{t("reuse.sourceSessions")}</h3>
        <span className="reuse-panel__section-note">{t("reuse.sourceSessionsHint")}</span>
      </div>
      <ul className="reuse-panel__sessions">
        {sources.map((s) => {
          const resolved = Boolean(s.resolvedScope && s.sessionPath);
          const row = (
            <>
              <span className={`reuse-panel__zone reuse-panel__zone--${zoneClass(s.bestZone)}`} aria-hidden="true" />
              <span className="reuse-panel__session-id" title={s.sessionId}>{s.sessionId}</span>
              <span className="reuse-panel__session-meta">
                {s.hits} {t("reuse.hitsCount")}
                {s.bestZone && <span className="reuse-panel__session-zone">{t(`reuse.zone.${s.bestZone as "hit" | "grey" | "miss"}`)}</span>}
              </span>
            </>
          );
          return (
            <li key={s.sessionId} className="reuse-panel__session">
              {resolved && onOpenTopic ? (
                <button
                  type="button"
                  className="reuse-panel__session-row"
                  onClick={() => onOpenTopic(s.resolvedScope || "global", s.workspaceRoot || "", s.sessionId, s.sessionPath)}
                  title={`${t("reuse.from")} ${s.sessionId}`}
                >
                  {row}
                </button>
              ) : (
                <span className={`reuse-panel__session-row reuse-panel__session-row--muted${resolved ? "" : " reuse-panel__session-row--unresolved"}`} title={resolved ? "" : t("reuse.unresolved")}>
                  {row}
                </span>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

// ── Hit list ──────────────────────────────────────────────────────────────

function HitList({ hits, t }: { hits: SemantixReuseView["hits"]; t: ReuseTranslator }) {
  if (hits.length === 0) return null;
  return (
    <section className="reuse-panel__section">
      <div className="reuse-panel__section-head">
        <h3 className="reuse-panel__section-title">{t("reuse.hits")}</h3>
        <span className="reuse-panel__section-note">{t("reuse.hitsHint")}</span>
      </div>
      <ul className="reuse-panel__hits">
        {hits.map((h, i) => (
          <li key={`${h.id}-${i}`} className="reuse-panel__hit">
            <span className={`reuse-panel__zone reuse-panel__zone--${zoneClass(h.zone)}`} aria-hidden="true" />
            <span className="reuse-panel__hit-score">{Math.round(h.score * 1000) / 1000}</span>
            <span className="reuse-panel__hit-id" title={h.content}>{h.id}</span>
            {h.source_session && <span className="reuse-panel__hit-from">{t("reuse.from")} {h.source_session}</span>}
          </li>
        ))}
      </ul>
    </section>
  );
}

// ── helpers ───────────────────────────────────────────────────────────────

type ReusePanelPropsOnOpen = (scope: string, workspaceRoot: string, topicId: string, sessionPath?: string) => void;

function zoneClass(zone: string): "hit" | "grey" | "miss" {
  return zone === "hit" || zone === "grey" ? zone : "miss";
}

function clamp01(v: number): number {
  if (Number.isNaN(v)) return 0;
  return Math.max(0, Math.min(1, v));
}

function compactCount(n: number): string {
  if (n >= 1e9) return (n / 1e9).toFixed(1) + "B";
  if (n >= 1e6) return (n / 1e6).toFixed(1) + "M";
  if (n >= 1e3) return (n / 1e3).toFixed(1) + "k";
  return String(n);
}
