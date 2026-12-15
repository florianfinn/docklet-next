import { Activity, CircleCheckBig, Download, ServerCog, ShieldAlert, Siren } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Link } from "react-router";
import { useTranslations } from "use-intl";

import { openActivity } from "@/features/activity/activity-store";
import type { ContainerInfo, Host, Stack, Tone } from "@/domain/model";
import { InfoHint } from "@/shared/components/info-hint";
import { InteractiveHoverCard } from "@/shared/components/interactive-hover-card";
import { SimulationBadge } from "@/shared/components/simulation-badge";
import { LuminousIcon, ToneDot } from "@/shared/components/tone";
import { cn } from "@/shared/lib/utils";
import { Button } from "@/shared/ui/button";
import { Card } from "@/shared/ui/card";
import { DotField } from "@/shared/visual/DotField";

import { headlineItems, type AttentionItem } from "./attention";
import { fleetBreakdown, fleetUnits, matchesFleetFilter, problemCounts, problemItems, type FleetBreakdown, type FleetFilter, type FleetUnit } from "./fleet-status";
import { FleetChips } from "./FleetChips";
import { orderHosts, setFleetView, useFleetView, type HostAreaSize } from "./fleet-view-store";
import { Switch } from "@/shared/ui/switch";
import { FleetLine } from "./FleetLine";
import { ConditionFeed } from "./ConditionFeed";
import { FleetRing } from "./FleetRing";
import { UnraidHiddenHint } from "@/shared/components/unraid-hidden-hint";
import { useVisibleContainers } from "@/shared/hooks/use-host-scope";
import { HostCards } from "./HostCards";

function PulseChip({ tone, icon, children, to, onClick }: { tone: Tone; icon: ReactNode; children: ReactNode; to?: string; onClick?: () => void }) {
  const cls = cn(
    "lift group inline-flex h-8 items-center gap-1.5 rounded-lg border border-(--tone)/30 bg-(--tone)/10 px-2.5 text-xs font-medium text-(--tone) outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 [&_svg]:size-3.5",
  );
  const inner = (
    <>
      <span className="tilt">{icon}</span>
      {children}
    </>
  );
  return to ? (
    <Link to={to} data-tone={tone} className={cls}>
      {inner}
    </Link>
  ) : (
    <button type="button" data-tone={tone} className={cls} onClick={onClick}>
      {inner}
    </button>
  );
}

/** Fleet totals the chips do not carry, one "?" away (calm-ui.md rule 1): units, containers, red units by cause, hidden stopped, updates. */
function FleetFacts({ b, hidden, updates }: { b: FleetBreakdown; hidden: number; updates: boolean }) {
  const t = useTranslations("dashboard.summary.facts");
  return (
    <InfoHint title={t("title")}>
      <span data-slot="fleet-facts" className="flex flex-col gap-0.5 tabular-nums">
        <span>{t("counts", { units: b.units, running: b.containersRunning, containers: b.containers })}</span>
        {b.down + b.unreachable > 0 && <span>{t("failed", { down: b.down, unreachable: b.unreachable })}</span>}
        {hidden > 0 && <span>{t("hidden", { count: hidden })}</span>}
        {updates && <span>{t("updates", { count: b.updates })}</span>}
      </span>
    </InfoHint>
  );
}

/** Problems chip with an honest breakdown: one per disconnected host, not per container on it. */
function ProblemsChip({ attention, breakdown }: { attention: AttentionItem[]; breakdown: FleetBreakdown }) {
  const t = useTranslations("dashboard.summary");
  const tb = useTranslations("dashboard.summary.breakdown");
  const counts = problemCounts(attention);
  const total = problemItems(attention).length;
  const tone: Tone = total ? "err" : "ok";
  return (
    <InteractiveHoverCard
      label={`${t("chips.problems", { count: total })}: ${tb("title")}`}
      contentClassName="w-80"
      triggerClassName="rounded-lg"
      content={
        <div className="text-xs">
          <div data-tone={tone} className="tone-surface flex items-center gap-2.5 p-3.5">
            <LuminousIcon tone={tone} className="size-8 [&_svg]:size-4">
              <Siren />
            </LuminousIcon>
            <span className="text-sm font-semibold text-(--tone)">{tb("title")}</span>
          </div>
          <ul className="flex flex-col gap-2 p-3.5">
            {total === 0 && <li className="text-muted-foreground">{tb("none")}</li>}
            {counts.offline ? (
              <li className="flex gap-2">
                <span data-tone="err" className="mt-1 inline-block h-2 w-3.5 shrink-0 rounded-[2px] border-2 border-dashed border-(--tone)" aria-hidden />
                <span>
                  <span className="font-medium">{tb("offline", { count: counts.offline })}</span>
                  <span className="block text-muted-foreground">{tb("offlineSub", { units: breakdown.unreachable, containers: breakdown.containersUnreachable })}</span>
                </span>
              </li>
            ) : null}
            {(["unhealthy", "runtimeFailed", "failed", "disk"] as const).map((k) =>
              counts[k] ? (
                <li key={k} className="flex gap-2">
                  <ToneDot tone="err" className="mt-1" />
                  <span>
                    <span className="font-medium">{tb(k, { count: counts[k] ?? 0 })}</span>
                    {/* The ring counts stacks and groups, so its red number can differ (calm-ui.md S3). */}
                    {k === "runtimeFailed" && <span className="block text-muted-foreground">{tb("runtimeFailedSub", { units: breakdown.down })}</span>}
                  </span>
                </li>
              ) : null,
            )}
            <li className="text-[11px] text-muted-foreground">{tb("separate")}</li>
          </ul>
          <div className="flex gap-2 border-t border-border/50 bg-muted/40 p-2.5">
            {counts.offline ? (
              <Button asChild size="sm" variant="secondary" className="flex-1">
                <Link to="/hosts">{tb("toHosts")}</Link>
              </Button>
            ) : null}
            <Button asChild size="sm" variant="secondary" className="flex-1">
              <Link to="/stacks">{tb("toStacks")}</Link>
            </Button>
          </div>
        </div>
      }
    >
      <span data-tone={tone} data-slot="problems-chip" className="lift inline-flex h-8 items-center gap-1.5 rounded-lg border border-(--tone)/30 bg-(--tone)/10 px-2.5 text-xs font-medium text-(--tone) [&_svg]:size-3.5">
        <Siren />
        {t("chips.problems", { count: total })}
      </span>
    </InteractiveHoverCard>
  );
}

interface OpsSummaryProps {
  hosts: Host[];
  allHostsCount: number;
  stacks: Stack[];
  containers: ContainerInfo[];
  attention: AttentionItem[];
  attentionText: (item: AttentionItem) => string;
  updates: number;
  /** Target of the updates chip; the page picks the list that holds the counted updates. */
  updatesTo?: string;
  /** Images with critical/high findings, grouped like the attention list; undefined when security is unknown. */
  critical: number | undefined;
  securityNotScanned?: boolean;
  runningActions: number;
  editing: boolean;
  animate: boolean;
  duration: number;
}

/** Per-user choice to leave stacks stopped on purpose out of the rings (#596); the stopped chip keeps their count. */
function StoppedToggle() {
  const t = useTranslations("dashboard.ring");
  const view = useFleetView();
  return (
    <div className="flex flex-wrap items-center justify-center gap-x-3 gap-y-1 text-xs text-muted-foreground" data-slot="stopped-toggle">
      <label className="inline-flex min-h-8 cursor-pointer items-center gap-2">
        <Switch checked={view.hideStopped} onCheckedChange={(checked) => setFleetView({ hideStopped: checked })} aria-label={t("hideStopped")} />
        {t("hideStopped")}
      </label>
    </div>
  );
}

/** Joint ring, one ring per host or status lines; all read the same stack units. */
function FleetVisual({ hosts, units, allUnits, label, center, facts }: { hosts: Host[]; units: FleetUnit[]; allUnits: FleetUnit[]; label: string; center: { value: string; caption: string }; facts: (line: boolean) => ReactNode }) {
  const t = useTranslations("dashboard.ring");
  const view = useFleetView();
  const [pinned, setPinned] = useState<FleetFilter | null>(null);
  const [hovered, setHovered] = useState<FleetFilter | null>(null);
  // A filter without units in the ring (e.g. stopped ones hidden) highlights nothing instead of dimming every segment.
  const wanted = hovered ?? pinned;
  const highlight = wanted && units.some((u) => matchesFleetFilter(u, wanted)) ? wanted : null;
  const hiddenUnraid = useVisibleContainers().hiddenUnraid;
  const hint = <><UnraidHiddenHint count={hiddenUnraid} /><StoppedToggle /></>;
  if (view.mode === "line") return <div className="flex flex-col items-center gap-3"><FleetLine hosts={hosts} units={units} label={label} /><div className="flex items-center gap-2"><UnraidHiddenHint count={hiddenUnraid} />{facts(true)}</div></div>;
  // Chips count every unit, so "Hide stopped" changes neither their labels nor the row's width and wrapping.
  const chips = <div className="flex flex-wrap items-center justify-center gap-1.5"><FleetChips units={allUnits} visible={units} pinned={pinned} onPin={setPinned} onHover={setHovered} />{facts(false)}</div>;
  if (view.mode === "perHost") {
    const size = Math.round(Math.max(130, view.ringSize * 0.66));
    return (
      <div className="flex flex-col items-center gap-3">
        <div className="flex flex-wrap justify-center gap-4" data-slot="fleet-rings">
          {hosts.map((h) => {
            const own = units.filter((u) => u.hostId === h.id);
            const running = own.filter((u) => u.state === "running" || u.state === "starting").length;
            return <FleetRing key={h.id} hosts={[h]} units={own} size={size} fan={view.fan} highlight={highlight} label={t("hostRingLabel", { host: h.name, running, total: own.length })} center={{ value: `${running}/${own.length}`, caption: h.name }} />;
          })}
        </div>
        {hint}
        {chips}
        <ConditionFeed />
      </div>
    );
  }
  return (
    <div className="flex flex-col items-center gap-3">
      <FleetRing hosts={hosts} units={units} label={label} center={center} size={view.ringSize} fan={view.fan} highlight={highlight} />
      {hint}
      {chips}
      <ConditionFeed />
    </div>
  );
}

/** Shared all-host situation: fleet visual, verdict, pulse chips and per-host live cards. */
export function OpsSummary({ hosts: byName, allHostsCount, stacks, containers, attention, attentionText, updates, updatesTo = "/stacks", critical, securityNotScanned, runningActions, editing, animate, duration }: OpsSummaryProps) {
  const ts = useTranslations("security");
  const t = useTranslations("dashboard.summary");
  const tr = useTranslations("dashboard.ring");
  const view = useFleetView();
  const [areaPreview, setAreaPreview] = useState<HostAreaSize | null>(null);
  const area = areaPreview ?? view.hostArea;
  const hosts = orderHosts(byName, view.hostOrder);
  const units = fleetUnits(hosts, stacks, containers);
  const breakdown = fleetBreakdown(hosts, units);
  // Unraid containers of hosts the user excluded are already left out of `containers` (useVisibleContainers).
  // "Hide stopped" leaves out only units stopped on purpose; failed, unhealthy and unknown units stay (AUTO-3).
  const ringUnits = view.hideStopped && view.mode !== "line" ? units.filter((u) => u.state !== "stopped") : units;
  const ringBreakdown = fleetBreakdown(hosts, ringUnits);
  const ringRunning = ringBreakdown.running;
  const running = breakdown.running;
  const problems = problemItems(attention).length;
  const online = hosts.filter((h) => h.status === "online").length;
  const headline = headlineItems(attention);
  const calm = headline.length === 0;
  const unchecked = stacks.some((s) => s.services.some((svc) => svc.update.state === "unchecked")) || containers.some((c) => c.update.state === "unchecked");
  const top = headline[0];
  // The headline names crashed containers the ring shows, even when another item sorts first (#860).
  const crashed = attention.filter((a) => a.kind === "runtimeFailed");
  const verdictTone: Tone = calm ? "ok" : problems || headline.some((a) => a.tone === "err") ? "err" : "warn";

  const counts = { running, unhealthy: breakdown.unhealthy, down: breakdown.down, unreachable: breakdown.unreachable, stopped: breakdown.stopped + breakdown.unknown };
  const verdict = (
    // The column grows with the row; the calm, nearly opaque plate inside only wraps the text, in both themes.
    <div className="flex min-w-[min(100%,20rem)] flex-[1_1_20rem]" data-slot="ops-verdict">
      <div
        className="flex w-fit max-w-full flex-col gap-3 rounded-xl border border-border/50 bg-card/85 p-3.5 shadow-sm supports-[backdrop-filter]:bg-card/75 supports-[backdrop-filter]:backdrop-blur-sm"
        data-slot="ops-verdict-plate"
      >
        <div className="flex flex-wrap items-center gap-2 text-xs font-medium tracking-wide text-muted-foreground uppercase">
          {t("title")} · {hosts.length === allHostsCount ? t("scopeAll", { count: allHostsCount }) : t("scopeSome", { shown: hosts.length, count: allHostsCount })}
          <SimulationBadge className="normal-case" />
        </div>
        <div className="flex items-start gap-3">
          <LuminousIcon tone={verdictTone} className={cn("size-11", !calm && "animate-pulse-ring")}>
            {calm ? <CircleCheckBig /> : <Siren />}
          </LuminousIcon>
          <div className="min-w-0">
            <h2 data-tone={verdictTone} className="text-xl font-semibold tracking-tight text-(--tone)">
              {calm ? t("calm") : crashed.length ? t("runtimeFailed", { count: crashed.length, name: String(crashed[0]!.values.name), host: String(crashed[0]!.values.host) }) : t("attention", { count: headline.length })}
            </h2>
            <p className="text-sm text-muted-foreground">{calm ? unchecked && !updates ? t("uncheckedSub") : t("calmSub", { updates }) : t("attentionSub", { first: top ? attentionText(top) : "" })}</p>
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          <ProblemsChip attention={attention} breakdown={breakdown} />
          <PulseChip tone={updates ? "warn" : "ok"} icon={<Download />} to={updatesTo}>
            {t("chips.updates", { count: updates })}
          </PulseChip>
          <PulseChip tone={online === hosts.length ? "ok" : "err"} icon={<ServerCog />} to="/hosts">
            {t("chips.hosts", { online, total: hosts.length })}
          </PulseChip>
          <PulseChip tone={critical === undefined ? "info" : critical ? "warn" : "ok"} icon={<ShieldAlert />} to="/security">
            {securityNotScanned ? ts("notScanned") : critical === undefined ? t("securityUnknown") : t("chips.critical", { count: critical })}
          </PulseChip>
          {runningActions > 0 && (
            <PulseChip tone="accent" icon={<Activity className="animate-pulse" />} onClick={() => openActivity()}>
              {t("chips.running", { count: runningActions })}
            </PulseChip>
          )}
        </div>
      </div>
    </div>
  );
  const visual = (
    <FleetVisual hosts={hosts} units={view.mode === "line" ? units : ringUnits} label={view.mode === "line" ? tr("lineLabel", counts) : t("ringLabel", { running: ringRunning, unhealthy: ringBreakdown.unhealthy, down: ringBreakdown.down, unreachable: ringBreakdown.unreachable, stopped: ringBreakdown.stopped + ringBreakdown.unknown })} center={{ value: `${ringRunning}/${ringUnits.length}`, caption: t("ringCaption") }} allUnits={units} facts={(line) => <FleetFacts b={breakdown} hidden={units.length - ringUnits.length} updates={line && breakdown.updates > 0} />} />
  );
  const right = view.placement === "right";

  return (
    // data-slot names the summary for tests and styles, so data-glow opts the card into the edge light.
    <Card className="dot-grid @container/ops relative mb-6 gap-5 overflow-hidden p-5" data-slot="ops-summary" data-glow data-fleet-mode={view.mode} data-placement={view.placement}>
      <DotField />
      <div aria-hidden className="pointer-events-none absolute -top-24 -left-24 size-72 rounded-full bg-highlight/12 blur-3xl" />
      <div aria-hidden className="pointer-events-none absolute -right-20 -bottom-28 size-72 rounded-full bg-info/10 blur-3xl" />
      {/* Beside the visual, the host area takes w of 12 columns; its height follows its own rows, not the ring. */}
      <div
        className={cn("relative grid grid-cols-1 gap-5", right && "@min-[76rem]/ops:grid-cols-[minmax(0,var(--visual-share))_minmax(0,var(--host-share))] @min-[76rem]/ops:items-start")}
        style={{ "--visual-share": `${12 - area.w}fr`, "--host-share": `${area.w}fr` } as React.CSSProperties}
        data-slot="ops-layout"
      >
        {/* Visual and verdict share a row while both fit; otherwise the verdict wraps below with a readable width. */}
        <div className={cn("flex min-w-0 gap-6", view.mode === "line" ? "flex-col" : "flex-wrap items-center justify-center")}>
          {view.mode === "line" ? (
            <>
              {verdict}
              {visual}
            </>
          ) : (
            <>
              {/* Phones read the verdict first; the ring follows. */}
              <div className="flex max-w-full shrink-0 justify-center max-md:order-last">{visual}</div>
              {verdict}
            </>
          )}
        </div>
        {/* Beside the visual the host area sits at the bottom of the summary, whatever the ring's height. */}
        <div className={cn("min-w-0", right && "@min-[76rem]/ops:self-end")} data-slot="host-cards-column">
          <HostCards hosts={hosts} stacks={stacks} containers={containers} placement={view.placement} area={area} onAreaPreview={setAreaPreview} editing={editing} animate={animate} duration={duration} />
        </div>
      </div>
    </Card>
  );
}
