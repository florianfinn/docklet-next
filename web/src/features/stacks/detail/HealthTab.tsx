// Source: docklet-next/issues/636
// Revision: 7a44b4b5c32ccc64b68e027a5496fab1d26e90e2
// Retrieved: 2026-11-26
// License: Apache-2.0
// Deviations: Original M42 stack Health tab and reusable health details.

import { useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router";
import { useTranslations } from "use-intl";
import type { Host, Service, StackDetail } from "@/domain/model";
import { HISTORY_RANGES, type HistoryRange } from "@/domain/history";
import { RUNTIME_TONE, serviceRuntime } from "@/domain/status";
import { ToneBadge } from "@/shared/components/tone";
import { HealthDetails } from "@/shared/health/HealthDetails";
import { ToggleGroup, ToggleGroupItem } from "@/shared/ui/toggle-group";

const RANGE_KEY = { "24h": "r24h", "7d": "r7d", "30d": "r30d" } as const;

export function HealthTab({ stack, host }: { stack: StackDetail; host?: Host }) {
  const [range, setRange] = useState<HistoryRange>("24h");
  const [params] = useSearchParams();
  const content = useRef<HTMLDivElement>(null);
  const target = params.get("service");
  useEffect(() => {
    const root = content.current;
    const row = [...(root?.querySelectorAll<HTMLElement>("section[aria-label]") ?? [])].find(el => el.getAttribute("aria-label") === target);
    if (!root || !row) return;
    let stopped = false;
    const centre = () => { if (!stopped) row.scrollIntoView({ block: "center" }); };
    centre(); row.focus({ preventScroll: true });
    const observer = new ResizeObserver(centre);
    observer.observe(root);
    const stop = () => { stopped = true; observer.disconnect(); };
    const onKey = (event: KeyboardEvent) => { if (["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "].includes(event.key)) stop(); };
    window.addEventListener("wheel", stop, { passive: true });
    window.addEventListener("touchstart", stop, { passive: true });
    window.addEventListener("keydown", onKey);
    const timer = window.setTimeout(stop, 10_000);
    return () => { stop(); window.clearTimeout(timer); window.removeEventListener("wheel", stop); window.removeEventListener("touchstart", stop); window.removeEventListener("keydown", onKey); };
  }, [target, stack.id]);
  const t = useTranslations("history");
  return <div ref={content} className="grid gap-4">
    <ToggleGroup type="single" variant="outline" value={range} aria-label={t("rangeLabel")} onValueChange={(v) => { if (v) setRange(v as HistoryRange); }}>
      {HISTORY_RANGES.map((r) => <ToggleGroupItem key={r} value={r}>{t(`ranges.${RANGE_KEY[r]}`)}</ToggleGroupItem>)}
    </ToggleGroup>
    {stack.services.map((service) => <ServiceHealth key={service.name} service={service} host={host} hostId={stack.hostId} stackId={stack.id} range={range} />)}
  </div>;
}

function ServiceHealth({ service, host, hostId, stackId, range }: { service: Service; host?: Host; hostId: string; stackId: string; range: HistoryRange }) {
  const t = useTranslations("common.status");
  const status = serviceRuntime(service, host);
  return <section tabIndex={-1} aria-label={service.name} className="grid min-w-0 scroll-mt-24 gap-3 rounded-xl border p-4 outline-none focus:ring-2 focus:ring-ring">
    <h3 className="flex items-center gap-3 font-medium">{service.name}<ToneBadge tone={RUNTIME_TONE[status]}>{t(status)}</ToneBadge></h3>
    <HealthDetails showHistory key={service.containerId ?? "none"} containerId={service.containerId} condition={service.condition} state={service.state} logsHref={`/stacks/${encodeURIComponent(stackId)}?tab=logs&service=${encodeURIComponent(service.name)}`} historyRef={service.containerName ? { hostId, name: service.containerName } : undefined} range={range} />
  </section>;
}
