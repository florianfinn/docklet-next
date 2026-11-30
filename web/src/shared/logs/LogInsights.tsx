// Source: docklet-next/docs/design/log-health-insights.md
// Revision: 1829fa7776d511dab9604d9b5e3a81cfc7c55640
// Retrieved: 2026-11-28
// License: Apache-2.0
// Deviations: Original M47 Health and Logs implementation and deterministic regression evidence.

import { useTranslations } from "use-intl";
import type { LogLine } from "@/domain/model";
import { Button } from "@/shared/ui/button";
import { logGap } from "@/data/log-buffer";
import { densityBins, timeRange } from "./derive";
import { BinStrip, type StripBin } from "./BinStrip";
import { formatLogSpan, formatLogStamp } from "./log-time";

export function RepeatButton({ count, expanded, onClick }: { count?: number; expanded: boolean; onClick: () => void }) {
  const t = useTranslations("stacks.logs");
  return count ? <button type="button" className="ml-2 rounded border px-1 font-sans" aria-expanded={expanded} aria-label={t(expanded ? "collapseRepeats" : "expandRepeats", { count })} onClick={onClick}>×{count}</button> : null;
}
type Translate = (key: "densityBin" | "densityBinAt" | "densityEmpty", values?: Record<string, string | number>) => string;
function densityStrip(lines: readonly LogLine[], range: ReturnType<typeof timeRange>, t: Translate, onSelect: (id: string) => void): StripBin[] {
  if (!lines.some((line) => Number.isFinite(Date.parse(line.ts)))) return Array.from({ length: 60 }, () => ({ tone: "bg-muted", label: t("densityEmpty") }));
  const bins = densityBins(lines, range);
  return bins.map((bin) => {
    // A bin inside one second names one instant, like formatLogSpan.
    const start = formatLogStamp(bin.start), instant = start === formatLogStamp(bin.end);
    const counts = { errors: bin.errors, warnings: bin.warnings };
    return bin.errors + bin.warnings > 0
      ? { tone: bin.errors ? "bg-destructive/70" : "bg-warning/70", label: instant ? t("densityBinAt", { ...counts, time: start }) : t("densityBin", { ...counts, start, end: formatLogStamp(bin.end, false) }), onSelect: () => bin.firstId && onSelect(bin.firstId) }
      : { tone: "bg-muted", label: formatLogSpan(bin.start, bin.end) };
  });
}
/** Reusable density over the loaded, filtered lines, independent of repeat presentation.
 * Given `services`, rows stay fixed to them, so quiet services keep an empty row instead of shifting the layout.
 * All rows share the time axis of the whole selection, so equal positions mean equal times. */
export function LogDensity({ lines, byService = false, services, onSelect }: { lines: LogLine[]; byService?: boolean; services?: readonly string[]; onSelect: (id: string) => void }) {
  const t = useTranslations("stacks.logs");
  // Lines outside `services` (e.g. stack-wide stream errors without a service) keep their own row.
  const present = lines.filter((l) => logGap(l) === undefined).map((l) => l.service);
  const sources = byService ? [...new Set([...(services ?? []), ...present])] : [""], range = timeRange(lines);
  return <div className="grid gap-1 border-b p-2">{sources.map((source) => {
    const own = byService ? lines.filter((l) => l.service === source) : lines;
    return <div key={source} className="flex items-center gap-2">
      {byService && <span className="w-28 truncate text-xs">{source || t("delivery.unknownSource")}</span>}
      <BinStrip label={t("density")} bins={densityStrip(own, range, (key, values) => t(key, values), onSelect)} />
      {!own.some((l) => logGap(l) === undefined) && <span className="sr-only">{t("densityEmpty")}</span>}
    </div>;
  })}</div>;
}
export function ErrorJump({ jump }: { jump: (direction: -1 | 1) => void }) {
  const t = useTranslations("stacks.logs");
  return <><Button size="sm" variant="outline" onClick={() => jump(-1)}>{t("previousError")}</Button><Button size="sm" variant="outline" onClick={() => jump(1)}>{t("nextError")}</Button></>;
}
