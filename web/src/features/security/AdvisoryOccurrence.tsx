// Source: docklet-next/issues/437
// Revision: 2c49b8db789d39b644e27a85a09e277707b4fe12
// Retrieved: 2026-11-09
// License: Apache-2.0
// Deviations: Original exact occurrence actions, split from AdvisoryContent. M21 #437: advisory detail. M51 #737: compact occurrence facts and inline-expand ignore reason with focus return. M55 #809: workload chips, host-image findings link and shared inventory update buttons. #812: containers grouped by Docklet stack with one action row; status text from the inventory.

import { ArrowRight, ChevronRight } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import { Link } from "react-router";
import { useFormatter, useTranslations } from "use-intl";
import { useContainers, useStacks } from "@/data/queries";
import { WorkloadChip } from "./WorkloadChip";
import { FixFirstActions } from "./WorkloadUpdateActions";
import { inventoryUpdate, UPDATE_TEXT_KEYS } from "./inventory-update";
import { occurrenceGroups } from "./occurrence-groups";
import { findingScopeHref } from "./finding-scope";
import { useAdapter } from "@/data/use-adapter";
import { useCapability } from "@/data/use-capability";
import type { AdvisoryOccurrence as Occurrence } from "@/data/vulnerability-advisory";
import { ToneBadge } from "@/shared/components/tone";
import { Badge } from "@/shared/ui/badge";
import { Button } from "@/shared/ui/button";
import { Field, FieldLabel } from "@/shared/ui/field";
import { Input } from "@/shared/ui/input";

import { CandidateVerdict } from "./CandidateChecks";
import { imageLabel, severityKey } from "./advisory-format";
import { SEVERITIES } from "./severity";

export function AdvisoryOccurrence({ hostId, occurrence: o, selected, usageAvailable = true }: { hostId: string; occurrence: Occurrence; selected: boolean; usageAvailable?: boolean }) {
  const t = useTranslations("security"), format = useFormatter(), adapter = useAdapter();
  const stacks = useStacks(), containers = useContainers();
  const capability = useCapability(o.ignored ? "unignore-vulnerability" : "ignore-vulnerability", { kind: "host", id: hostId });
  // The reason field stays hidden until the operator starts an ignore; typed text survives refetches.
  const [open, setOpen] = useState(false), [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false), [error, setError] = useState(false);
  const reasonId = useId(), input = useRef<HTMLInputElement>(null), trigger = useRef<HTMLButtonElement>(null), opened = useRef(false), returnFocus = useRef(false);
  // Focus moves into the revealed field and, after Cancel, back to the trigger that replaced it.
  useEffect(() => {
    if (open && !opened.current) input.current?.focus();
    if (!open && returnFocus.current) { returnFocus.current = false; trigger.current?.focus(); }
    opened.current = open;
  }, [open]);
  const act = async () => {
    setBusy(true); setError(false);
    try {
      if (o.ignored && o.ignoreId) await adapter.unignoreVulnerability(hostId, o.ignoreId);
      else { await adapter.ignoreVulnerability(hostId, o.vulnerabilityId, o, reason); setOpen(false); }
    } catch { setError(true); } finally { setBusy(false); }
  };
  const severity = severityKey(o.severity), tone = SEVERITIES.find((s) => s.key === severity)?.tone ?? "gray";
  const refs = [...o.imageRefs, o.imageId].join("\n");
  const groups = occurrenceGroups(hostId, o.containers);
  return <article data-occurrence data-selected={selected || undefined} aria-label={o.pkgName} className="flex min-w-0 flex-col gap-2 rounded-lg border bg-card p-3 text-sm data-[selected]:outline-2 data-[selected]:outline-primary">
    <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
      <span className="font-medium">{o.pkgName}</span>
      <span className="inline-flex min-w-0 flex-wrap items-center gap-1.5 font-mono text-xs">
        <span><span className="sr-only">{t("columns.installed")}: </span>{o.installedVersion}</span>
        <ArrowRight aria-hidden className="size-3 shrink-0 text-muted-foreground" />
        <span data-tone={o.fixedVersion ? "ok" : "gray"} className="font-semibold text-(--tone-text)">
          <span className="sr-only">{t("columns.fixed")}: </span>{o.fixedVersion || t("detail.noFixAvailable")}
        </span>
      </span>
      <ToneBadge tone={tone} className="h-5 px-1.5 text-[11px]">{t(`severities.${severity}`)}</ToneBadge>
      {o.ignored && <Badge variant="secondary">{t("detail.ignored")}</Badge>}
      {!o.ignored && !open && <Button ref={trigger} size="sm" variant="ghost" className="ml-auto h-7" aria-expanded={false} disabled={busy || !capability.available} title={capability.reason} onClick={() => setOpen(true)}>{t("detail.ignoreStart")}</Button>}
      {o.ignored && <Button size="sm" variant="ghost" className="ml-auto h-7" disabled={busy || !capability.available} title={capability.reason} onClick={() => void act()}>{t("detail.unignore")}</Button>}
    </div>
    <Link className="font-mono text-xs break-all text-foreground underline underline-offset-4" title={refs} to={findingScopeHref({ kind: "image", hostId, image: o.imageId })}>{imageLabel(o)}</Link>
    <p className="text-xs text-muted-foreground">
      {t("detail.completed")} {format.dateTime(new Date(o.lastCompletedScanAt), { dateStyle: "medium", timeStyle: "short" })} · {t("detail.latestAttempt")} {t(`detail.attempt.${o.latestAttemptStatus}`)}
    </p>
    {groups.length ? <ul className="flex flex-col gap-3 border-t pt-2">{groups.map(({ key, workload, members }) => {
      // The status text and the actions read the same inventory state; a Docklet stack gets one action row for all its containers.
      const updateText = t(`status.${UPDATE_TEXT_KEYS[inventoryUpdate(workload, stacks.data ?? [], containers.data ?? []).state]}`);
      return <li key={key} data-occurrence-workload={workload.kind} className="flex min-w-0 flex-col gap-1">
        {workload.kind === "stack" && <div className="flex min-w-0 flex-wrap items-baseline gap-x-2"><WorkloadChip workload={workload} /></div>}
        <ul className="flex min-w-0 flex-col gap-1">{members.map(({ c, container }) => <li key={c.id} className="flex min-w-0 flex-col gap-1">
          <div className="flex min-w-0 flex-wrap items-baseline gap-x-2">
            {workload.kind === "stack" && <ChevronRight aria-hidden className="size-3 shrink-0 text-muted-foreground" />}
            <WorkloadChip workload={container} />
            <span className="text-xs text-muted-foreground">{c.state}</span>
          </div>
          {!c.projectId && c.project && <p className="text-xs text-muted-foreground">{t("workload.foreign")}</p>}
          <CandidateVerdict host={hostId} occurrence={o} container={c} updateText={updateText} />
        </li>)}</ul>
        <FixFirstActions workload={workload} stacks={stacks.data ?? []} containers={containers.data ?? []} showStatus={false} showFindings={false} showForeign={false} />
      </li>;
    })}</ul> : <p className="border-t pt-2">{t(usageAvailable ? "detail.noContainers" : "detail.usageUnavailable")}</p>}
    {!o.ignored && open && <div className="flex flex-col gap-2 rounded-md border bg-muted/40 p-2">
      <Field><FieldLabel htmlFor={reasonId}>{t("detail.reason")}</FieldLabel><Input ref={input} id={reasonId} value={reason} onChange={(e) => setReason(e.target.value)} maxLength={1000} /></Field>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" disabled={busy || !capability.available} title={capability.reason} onClick={() => void act()}>{t("detail.ignore")}</Button>
        <Button size="sm" variant="ghost" disabled={busy} onClick={() => { returnFocus.current = true; setOpen(false); }}>{t("detail.ignoreCancel")}</Button>
      </div>
    </div>}
    {error && <p role="alert" className="text-destructive">{t("detail.actionFailed")}</p>}
  </article>;
}

