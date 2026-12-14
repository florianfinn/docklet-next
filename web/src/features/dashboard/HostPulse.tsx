import { Cpu, HardDrive, MemoryStick, Unplug } from "lucide-react";
import { InfoHint } from "@/shared/components/info-hint";
import { useTranslations } from "use-intl";

import { useMetrics } from "@/data/live";
import { formatGb } from "@/domain/format";
import { hostTone } from "@/domain/hosts";
import { METRICS_HISTORY_SAMPLES, type Host } from "@/domain/model";
import { Sparkline } from "@/shared/component-set/sparkline";
import { Meter } from "@/shared/components/meter";
import { ToneBadge, ToneDot } from "@/shared/components/tone";
import { cn } from "@/shared/lib/utils";

import { smoothHistory } from "./smooth-history";
import { unreadableRows } from "@/domain/unreadable";

/** Host resource samples remain visible with their observation notice on disconnect. */
export function HostPulse({ host, stacks, containers, className }: { host: Host; stacks: number; containers: number; className?: string }) {
  const unreadable = unreadableRows(host.inventory, ["stacks", "containers"]).count;
  const t = useTranslations("dashboard.summary");
  const td = useTranslations("dashboard");
  const tc = useTranslations("common.host");
  const m = useMetrics((s) => s?.hosts[host.id]);
  const offline = host.status !== "online";
  const pending = host.status === "pending";
  return (
    <article
      data-glow
      style={{ "--host": host.color } as React.CSSProperties}
      className={cn(
        // Opaque card surface: the moving dot field behind the summary never shows through text or charts.
        "lift relative flex h-full min-w-0 flex-col gap-3 overflow-hidden rounded-xl border bg-[color-mix(in_oklch,var(--card),var(--foreground)_4%)] p-3.5 shadow-sm",
        "before:absolute before:inset-y-0 before:left-0 before:w-[3px] before:bg-(--host)",
        className,
      )}
    >
      <header className="flex items-center gap-2">
        <span className="size-2.5 rounded-[3px] bg-(--host)" aria-hidden />
        <h3 className="font-semibold tracking-tight">{host.name}</h3>
        <ToneBadge tone={host.connection === "edge" ? "info" : "accent"} className="h-5 px-1.5 text-[10.5px]">
          {host.connection === "edge" ? tc("edge") : tc("direct")}
        </ToneBadge>
        <span className="ml-auto flex items-center gap-1.5 text-[11px] text-muted-foreground">
          <ToneDot tone={hostTone(host)} pulse={offline} />
          {tc(host.status)}
        </span>
      </header>
      {/* Grows when the card stretches to the host area's height; the smoothed CPU bars take the extra space. Meters show the raw sample. */}
      <div className="flex min-h-9 flex-1 items-end justify-between gap-3">
        <div className="shrink-0 text-[11px] leading-tight text-muted-foreground">
          <div>{host.os}</div>
          <div>
            {t("hostStacks", { count: stacks })} · {t("hostContainers", { count: containers })}
            {unreadable > 0 && <span className="text-warning"> · {t("hostUnreadable", { count: unreadable })}</span>}
          </div>
        </div>
        {m && <Sparkline data={smoothHistory(m.cpuHistory)} type="bar" slots={METRICS_HISTORY_SAMPLES} color={offline ? "var(--muted-foreground)" : host.color} domain={[0, 100]} className="h-auto min-h-9 w-[45%] max-w-64 min-w-28 self-stretch" label={t("cpuHistory", { name: host.name })} />}
      </div>
      {pending ? (
        <p className="flex items-center gap-1.5 text-xs text-info">
          <Unplug className="size-3.5" aria-hidden />
          {t("pending")}
        </p>
      ) : !m ? (
        // Missing metrics are no fault of the host (calm-ui.md S3): a quiet dash, the reason in its name.
        <p data-slot="metrics-missing" className="flex items-center gap-1 text-xs text-muted-foreground"><span aria-hidden>–</span><InfoHint title={td("metricsUnavailable")}>{td("metricsUnavailable")}</InfoHint></p>
      ) : (
        <div className="grid grid-cols-3 gap-2.5">
          <Meter label={t("cpuLabel")} icon={<Cpu />} value={m.cpu} size="sm" color={host.color} sub={t("cores", { count: m.cpuCores ?? host.cpuCores })} />
          <Meter label={t("memoryLabel")} icon={<MemoryStick />} value={m.mem} size="sm" color={host.color} sub={t("of", { total: formatGb(m.memTotalGb ?? host.memTotalGb) })} />
          {!m.diskUnavailable && <Meter label={t("diskLabel")} icon={<HardDrive />} value={m.disk} size="sm" color={host.color} sub={t("of", { total: formatGb(m.diskTotalGb ?? host.diskTotalGb) })} />}
        </div>
      )}
    </article>
  );
}
