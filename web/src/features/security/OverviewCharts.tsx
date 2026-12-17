import { SCAN_STATUS_KEYS } from "@/data/wire-catalogue-states";
import { scopedKey } from "@/data/wire-catalogue";
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";
import { useState } from "react";
import { useTranslations } from "use-intl";

import { formatDate, formatTime, formatTimeZone } from "@/domain/format";
import { zonedParts } from "@/domain/schedule";
import type { Host, ScanRun } from "@/domain/model";
import { useChartTooltipDismiss } from "@/shared/lib/chart-tooltip-dismiss";
import { cn } from "@/shared/lib/utils";
import { Button } from "@/shared/ui/button";
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/shared/ui/chart";
import { Popover, PopoverContent, PopoverTrigger } from "@/shared/ui/popover";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/shared/ui/tooltip";

import { SEVERITIES } from "./severity";

export function TrendChart({ history, animate, hosts }: { history: ScanRun[]; animate: boolean; hosts?: Map<string, Host> }) {
  const t = useTranslations("security");
  const { ref: tooltipRef, active: tooltipActive } = useChartTooltipDismiss();
  const data = history.toSorted((a, b) => Date.parse(a.at) - Date.parse(b.at)).filter((h) => h.sampled !== false).map((h) => ({ when: `${hosts?.get(h.hostId ?? "")?.name ?? h.hostId ?? ""} ${formatDate(h.at)} ${h.status ? t(scopedKey(SCAN_STATUS_KEYS[h.status], "security.")) : ""}`, manual: h.trigger === "manual", ...h.counts }));
  const config = Object.fromEntries(SEVERITIES.map((s) => [s.key, { label: t(`severities.${s.key}`), color: s.color }])) satisfies ChartConfig;
  if (!data.length) return <p className="text-sm text-muted-foreground">{t("historyEmpty")}</p>;
  return (
    <ChartContainer ref={tooltipRef} config={config} className="aspect-auto h-44 w-full" aria-label={t("trend.label")}>
      <BarChart data={data} margin={{ left: -20, right: 0, top: 10 }}>
        <CartesianGrid vertical={false} strokeDasharray="3 3" />
        <XAxis
          dataKey="when"
          tickLine={false}
          axisLine={false}
          fontSize={10}
          tick={({ x, y, payload, index }) => (
            <text x={x} y={Number(y) + 10} textAnchor="middle" className="fill-muted-foreground text-[10px]">
              {payload.value}
              {data[index]?.manual ? " ▲" : ""}
            </text>
          )}
        />
        <YAxis tickLine={false} axisLine={false} fontSize={10} />
        <ChartTooltip active={tooltipActive} content={<ChartTooltipContent />} />
        {[...SEVERITIES].reverse().map((s, i) => (
          <Bar key={s.key} dataKey={s.key} stackId="a" fill={`var(--color-${s.key})`} radius={i === SEVERITIES.length - 1 ? [3, 3, 0, 0] : 0} isAnimationActive={animate} animationDuration={600} />
        ))}
      </BarChart>
    </ChartContainer>
  );
}

const PREVIEW_RUNS = 8;

/** Scan days in the hub zone, newest first; hovering or tapping a day lists its runs with host, time and status. */
export function ScanTimeline({ history, hosts }: { history: ScanRun[]; hosts: Map<string, Host> }) {
  const t = useTranslations("security");
  const days = new Map<string, [ScanRun, ...ScanRun[]]>();
  for (const run of history.toSorted((a, b) => Date.parse(b.at) - Date.parse(a.at))) {
    const key = zonedParts(new Date(run.at), formatTimeZone()).date;
    days.set(key, [...(days.get(key) ?? []), run] as [ScanRun, ...ScanRun[]]);
  }
  return (
    <ul className="flex flex-wrap gap-1.5" aria-label={t("trend.history")}>
      {[...days].map(([day, runs]) => (
        <li key={day}>
          <ScanDay runs={runs} hosts={hosts} />
        </li>
      ))}
    </ul>
  );
}

function ScanDay({ runs: [latest, ...older], hosts }: { runs: [ScanRun, ...ScanRun[]]; hosts: Map<string, Host> }) {
  const t = useTranslations("security");
  const [open, setOpen] = useState(false);
  const [hover, setHover] = useState(false);
  const runs = [latest, ...older];
  const label = t("trend.day", { date: formatDate(latest.at), count: runs.length });
  const row = (r: ScanRun, index: number) => (
    <li key={`${r.hostId}:${r.id ?? index}`} className="tabular [overflow-wrap:anywhere]">
      {[formatTime(r.at), hosts.get(r.hostId ?? "")?.name ?? r.hostId, r.status && t(scopedKey(SCAN_STATUS_KEYS[r.status], "security."))].filter(Boolean).join(" · ")}
      {r.trigger === "manual" ? " ▲" : ""}
    </li>
  );
  const chronological = runs.toReversed();
  const preview = chronological.slice(0, PREVIEW_RUNS);
  // Hover previews the runs; a tap (touch) or click pins them in a popover that an outside press closes.
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Tooltip open={!open && hover} onOpenChange={setHover}>
        <TooltipTrigger asChild>
          <PopoverTrigger asChild>
            <Button type="button" variant="outline" size="xs" aria-label={label} className="tabular font-normal text-muted-foreground">
              {formatDate(latest.at)}
              {runs.length > 1 && <b className="font-medium text-foreground">{runs.length}</b>}
            </Button>
          </PopoverTrigger>
        </TooltipTrigger>
        <TooltipContent className="max-w-[min(20rem,var(--radix-tooltip-content-available-width))]">
          <ul className="flex flex-col gap-0.5 text-xs">
            {preview.map(row)}
            {runs.length > preview.length && <li>{t("trend.moreRuns", { count: runs.length - preview.length })}</li>}
          </ul>
        </TooltipContent>
      </Tooltip>
      <PopoverContent aria-label={label} className="flex max-h-(--radix-popover-content-available-height) w-auto max-w-[min(20rem,var(--radix-popover-content-available-width))] flex-col p-3">
        {/* Up to 30 runs per host fit a short phone screen only by scrolling; the list scrolls by touch and keyboard. */}
        <ul tabIndex={0} className="flex min-h-0 flex-col gap-0.5 overflow-y-auto overscroll-contain text-xs outline-none focus-visible:ring-2 focus-visible:ring-ring">
          {chronological.map(row)}
        </ul>
      </PopoverContent>
    </Popover>
  );
}

export function ShareBar({ parts, className }: { parts: { key: string; label: string; color: string; n: number }[]; className?: string }) {
  return (
    <div className={className}>
      <div className="flex h-2 gap-0.5" aria-hidden>
        {parts.map((p) => (p.n ? <span key={p.key} className="min-w-1 rounded-full transition-[flex-grow] duration-(--dur-slow)" style={{ flexGrow: p.n, background: p.color }} title={`${p.label}: ${p.n}`} /> : null))}
      </div>
      <ul className="mt-2.5 flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted-foreground">
        {parts.map((p) => (
          <li key={p.key} className="flex items-center gap-1.5">
            <i className="size-2 rounded-full" style={{ background: p.color }} aria-hidden />
            {p.label} <b className="font-medium text-foreground tabular">{p.n}</b>
          </li>
        ))}
      </ul>
    </div>
  );
}

export function SevDot({ color, className }: { color: string; className?: string }) {
  return <i aria-hidden className={cn("inline-block size-2 shrink-0 rounded-full", className)} style={{ background: color }} />;
}
