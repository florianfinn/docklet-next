// Source: docklet-next/docs/design/log-health-insights.md
// Revision: 0eb90bfa3ef60a786b02b25aeacad5118e692b40
// Retrieved: 2026-11-28
// License: Apache-2.0
// Deviations: Original disruption timeline and bounded combined log window for #693.

import { useContainers, useHosts } from "@/data/queries";
import { inventoryHostAnswer } from "@/data/inventory-recovery";
import { formatInstant } from "@/domain/format";
import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { useTranslations } from "use-intl";
import { useAdapter } from "@/data/use-adapter";
import type { LogReadResult } from "@/data/api";
import { logLifetime } from "@/data/log-buffer";
import type { LogLine } from "@/domain/model";
import { LogDensity, ErrorJump } from "@/shared/logs/LogInsights";
import { Button } from "@/shared/ui/button";
import type { WindowSelection } from "./participants";
interface Read { lines: LogLine[]; result?: LogReadResult }
// Up to 20 participants × 2,000 lines keeps the merged, rendered window within 40,000 rows.
const PARTICIPANT_LINES = 2000;
const NO_IDS: Record<string, string> = {};
const NO_READS: Record<string, Read> = {};
export function CombinedWindow({ selection }: { selection: WindowSelection }) {
  const t = useTranslations("disruptions"), adapter = useAdapter();
  const containers = useContainers(), hosts = useHosts();
  const [resolved, setResolved] = useState<{ selection: WindowSelection; ids: Record<string, string> }>();
  const frozen = resolved?.selection === selection ? resolved.ids : NO_IDS;
  const participants = useMemo(() => selection.participants.map(p => ({ ...p, id: p.id ?? frozen[`${p.hostId}:${p.name}`] ?? (inventoryHostAnswer(containers.data, hosts.data?.find(h => h.id === p.hostId), containers.isFetching && !containers.data, containers.isError) === "current" ? containers.data?.find(c => c.hostId === p.hostId && c.name === p.name)?.id : undefined) })), [selection, frozen, containers.data, containers.isFetching, containers.isError, hosts.data]);
  {
    const ids = Object.fromEntries(participants.filter(p => p.id).map(p => [`${p.hostId}:${p.name}`, p.id!]));
    if (Object.keys(ids).some(k => frozen[k] !== ids[k])) setResolved({ selection, ids });
  }
  const lifetime = logLifetime(adapter.subscribeLogs);
  const generation = useSyncExternalStore(lifetime.listen, lifetime.version, lifetime.version);
  const [attempt, setAttempt] = useState(0);
  const [view, setView] = useState<{ selection: WindowSelection; adapter: typeof adapter; generation: number; attempt: number; reads: Record<string, Read> }>();
  const [focused, setFocused] = useState("");
  const active = useRef<{ selection: WindowSelection; adapter: typeof adapter; generation: number; attempt: number; controller: AbortController; started: Set<string> } | undefined>(undefined);
  useEffect(() => {
    if (!active.current || active.current.controller.signal.aborted || active.current.selection !== selection || active.current.adapter !== adapter || active.current.generation !== generation || active.current.attempt !== attempt) {
      active.current?.controller.abort();
      active.current = { selection, adapter, generation, attempt, controller: new AbortController(), started: new Set() };
    }
    const { controller, started } = active.current;
    // Each newly resolved participant starts once; established reads keep their identity.
    const update = (id: string, lines?: LogLine[], result?: LogReadResult) => {
      if (controller.signal.aborted) return;
      setView((old) => {
        const reads = old?.selection === selection && old.adapter === adapter && old.generation === generation && old.attempt === attempt ? old.reads : {};
        return { selection, adapter, generation, attempt, reads: { ...reads, [id]: { lines: [...(reads[id]?.lines ?? []), ...(lines ?? [])], result } } };
      });
    };
    for (const p of participants) if (p.id) {
      const id = p.id;
      if (started.has(id)) continue;
      started.add(id);
      void adapter.readLogs({ kind: "container", id }, { since: selection.since, until: selection.until, tail: "all", maxLines: PARTICIPANT_LINES, maxBytes: 1024 * 1024 }, (lines) => update(id, lines), controller.signal).then((result) => update(id, undefined, result)).catch(() => update(id, undefined, { reason: "unavailable", lines: 0, bytes: 0 }));
    }
  }, [selection, adapter, generation, attempt, participants]);
  useEffect(() => () => { active.current?.controller.abort(); }, []);
  const reads = view?.selection === selection && view.adapter === adapter && view.generation === generation && view.attempt === attempt ? view.reads : NO_READS;
  const lines = useMemo(() => participants.flatMap((p) => (p.id ? reads[p.id]?.lines ?? [] : []).map((line, i) => ({ ...line, id: `${p.id}:${i}`, service: `${p.name} · ${p.host} [${p.id}]` }))).sort((a, b) => Date.parse(a.ts) - Date.parse(b.ts)), [participants, reads]);
  const focus = (id: string) => { setFocused(id); document.getElementById(`disruption-log-${id}`)?.scrollIntoView?.({ block: "nearest" }); };
  const jump = (direction: -1 | 1) => {
    const marked = lines.filter((l) => l.level === "error" || l.level === "warn");
    const index = marked.findIndex((l) => l.id === focused);
    const next = index < 0 ? marked.at(direction === 1 ? 0 : -1) : marked[(index + direction + marked.length) % marked.length];
    if (next) focus(next.id);
  };
  return <section className="grid min-w-0 gap-3 rounded-xl border p-4" aria-label={t("combined")}>
    <h2 className="text-lg font-semibold">{t("combined")}</h2><p>{formatInstant(selection.since)} – {formatInstant(selection.until)}</p>
    {selection.omitted > 0 && <p role="status">{t("omitted", { count: selection.omitted })}</p>}
    <ul>{participants.map((p) => {
      const read = p.id ? reads[p.id] : undefined;
      return <li key={`${p.hostId}:${p.name}`}><span>{p.name} · {p.host}{p.id ? ` [${p.id}]` : ""}</span>{!p.id ? <p>{t(inventoryHostAnswer(containers.data, hosts.data?.find(h => h.id === p.hostId), containers.isFetching && !containers.data, containers.isError) === "current" ? "missing" : inventoryHostAnswer(containers.data, hosts.data?.find(h => h.id === p.hostId), containers.isFetching && !containers.data, containers.isError) === "loading" ? "inventoryLoading" : "inventoryUnavailable")}</p> : read?.result?.reason === "unavailable" ? <p role="status">{t("unavailable")}</p> : read?.result ? <>{read.lines.length === 0 && <p>{t("emptyLogs")}</p>}{(read.result.reason === "cap-lines" || read.result.reason === "cap-bytes") && <p>{t("capped")}</p>}{read.result.reason === "interrupted" && <p role="alert">{t("interrupted")}</p>}</> : <p role="status">{t("loading")}</p>}</li>;
    })}</ul>
    <div className="flex flex-wrap gap-2"><ErrorJump jump={jump} /><Button variant="outline" onClick={() => setAttempt((n) => n + 1)}>{t("retry")}</Button></div>
    <LogDensity lines={lines} onSelect={focus} />
    <ol className="max-h-96 overflow-auto font-mono text-xs">{lines.map((l) => <li key={l.id} id={`disruption-log-${l.id}`} className={focused === l.id ? "bg-muted" : ""}><time>{formatInstant(l.ts)}</time> [{l.service}] {l.message}</li>)}</ol>
  </section>;
}
