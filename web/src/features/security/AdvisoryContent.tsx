// Source: docklet-next/issues/437
// Revision: 2c49b8db789d39b644e27a85a09e277707b4fe12
// Retrieved: 2026-11-09
// License: Apache-2.0
// Deviations: Original shared plain-text advisory content and exact occurrence actions. M21 #437: advisory detail; R1 NB-5 instant ordering. M21 #438: candidate checks and verified updates. M26 #445: tuple-wide duplicate selection and ordinal React keys. M51 #737: severity header, summary first, readable description, compact metadata, collapsed references grouped by host.

import { ChevronDown, ExternalLink } from "lucide-react";
import type { ReactNode } from "react";
import { useFormatter, useTranslations } from "use-intl";
import type { Host } from "@/domain/model";
import type { AdvisoryRead } from "@/data/vulnerability-advisory";
import { QueryError } from "@/shared/components/page";
import { ToneBadge } from "@/shared/components/tone";
import { Alert, AlertDescription } from "@/shared/ui/alert";
import { Badge } from "@/shared/ui/badge";
import { Button } from "@/shared/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/shared/ui/collapsible";
import { Skeleton } from "@/shared/ui/skeleton";

import { AdvisoryOccurrence } from "./AdvisoryOccurrence";
import { CandidateChecks } from "./CandidateChecks";
import { occurrenceSelectionKey, selectionFor } from "./advisory-selection";
import { cvssShown, groupReferences, highestSeverity, paragraphs, shortImageId, summarize } from "./advisory-format";
import { SEVERITIES } from "./severity";

function Fact({ label, children }: { label: ReactNode; children: ReactNode }) {
  return <div className="flex min-w-0 flex-col gap-0.5 rounded-lg border bg-muted/30 px-3 py-2">
    <dt className="text-xs text-muted-foreground">{label}</dt>
    <dd className="text-sm font-medium">{children}</dd>
  </div>;
}

function References({ references }: { references: readonly string[] }) {
  const t = useTranslations("security.detail"), { groups, plain } = groupReferences(references);
  return <Collapsible>
    <CollapsibleTrigger asChild><Button variant="ghost" size="sm" className="group -ml-2"><ChevronDown aria-hidden className="transition-transform group-data-[state=open]:rotate-180" />{t("references", { count: references.length })}</Button></CollapsibleTrigger>
    <CollapsibleContent className="flex flex-col gap-3 pt-2">
      {groups.map((g) => <section key={g.host} className="flex min-w-0 flex-col gap-1" aria-label={g.host}>
        <h4 className="text-xs font-medium text-muted-foreground">{g.host} · {g.links.length}</h4>
        <ul className="flex flex-col gap-1 text-sm">{g.links.map((link, i) => <li key={i} className="min-w-0">
          <a href={link.href} title={link.href} target="_blank" rel="noopener noreferrer" className="inline-flex max-w-full items-center gap-1 break-all underline-offset-4 hover:underline">{link.label}<ExternalLink aria-hidden className="size-3 shrink-0" /></a>
        </li>)}</ul>
      </section>)}
      {!!plain.length && <section className="flex min-w-0 flex-col gap-1" aria-label={t("otherReferences")}>
        <h4 className="text-xs font-medium text-muted-foreground">{t("otherReferences")}</h4>
        <ul className="flex flex-col gap-1 text-sm break-all">{plain.map((ref, i) => <li key={i}>{ref}</li>)}</ul>
      </section>}
    </CollapsibleContent>
  </Collapsible>;
}

export function AdvisoryContent({ data, error, hosts, selected, onRetry }: { data?: AdvisoryRead; error?: unknown; hosts: Map<string, Host>; selected?: string | null; onRetry: () => void }) {
  const t = useTranslations("security"), format = useFormatter();
  if (error) return <QueryError error={error} onRetry={onRetry} />;
  if (!data) return <div aria-busy="true"><Skeleton className="h-36 w-full" /></div>;
  // Newest modification instant first (offsets differ across hosts), missing dates last, then host list order.
  const modified = (date?: string) => { const ms = date ? Date.parse(date) : NaN; return Number.isNaN(ms) ? -Infinity : ms; };
  const representatives = data.hosts.flatMap((h) => h.detail?.advisory ? [{ hostId: h.hostId, advisory: h.detail.advisory }] : []).sort((a, b) => modified(b.advisory.lastModifiedDate) - modified(a.advisory.lastModifiedDate) || 0);
  const representative = representatives[0], a = representative?.advisory;
  const occurrences = data.hosts.flatMap((h) => h.detail?.occurrences ?? []);
  const severity = highestSeverity(occurrences, a?.severity), tone = SEVERITIES.find((s) => s.key === severity)?.tone ?? "gray";
  const summary = summarize(data), cvss = a?.cvss;
  const score = cvss && cvssShown(cvss.v3Score) ? cvss.v3Score : cvss && cvssShown(cvss.v2Score) ? cvss.v2Score : undefined;
  const sourceImage = a && data.hosts.find((h) => h.hostId === representative.hostId)?.detail?.occurrences.find((o) => o.imageId === a.sourceOccurrence.imageId)?.imageRefs[0]?.split("@")[0];
  const date = (value: string) => format.dateTime(new Date(value), { dateStyle: "medium" });
  const fixed = [...summary.fixed.slice(0, 3), ...(summary.fixed.length > 3 ? [t("detail.more", { count: summary.fixed.length - 3 })] : []), ...(summary.unfixed ? [t("detail.noFixAvailable")] : [])];
  return <div className="flex min-w-0 flex-col gap-6 [overflow-wrap:anywhere]">
    {a && <section className="flex min-w-0 flex-col gap-4" aria-label={a.title || a.vulnerabilityId}>
      <div className="flex min-w-0 flex-col gap-2">
        <h2 className="text-lg leading-snug font-semibold">{a.title || a.vulnerabilityId}</h2>
        <div className="flex flex-wrap items-center gap-2" data-advisory-badges>
          <ToneBadge tone={tone} data-severity={severity}>{t(`severities.${severity}`)}</ToneBadge>
          {score !== undefined && <Badge variant="outline" className="h-6 rounded-lg px-2.5">{t("detail.score", { score: format.number(score, { minimumFractionDigits: 1, maximumFractionDigits: 1 }) })}</Badge>}
          {a.kev && <ToneBadge tone="err" data-kev>{t("kev")}</ToneBadge>}
          {a.epss !== undefined && <Badge variant="outline" className="h-6 rounded-lg px-2.5">{t("detail.epssValue", { value: format.number(a.epss, { style: "percent", maximumFractionDigits: 2 }) })}</Badge>}
        </div>
      </div>
      <dl className="grid grid-cols-2 gap-2" data-advisory-summary>
        <Fact label={t("detail.fixedIn")}>{fixed.length ? fixed.join(", ") : t("detail.noFixAvailable")}</Fact>
        <Fact label={t("detail.affected")}>{t("detail.affectedImages", { count: summary.images })} · {summary.containersKnown ? t("detail.affectedContainers", { count: summary.containers }) : summary.containers ? t("detail.affectedContainersAtLeast", { count: summary.containers }) : t("detail.affectedContainersUnknown")}</Fact>
        {a.publishedDate && <Fact label={t("detail.published")}>{date(a.publishedDate)}</Fact>}
        {a.lastModifiedDate && <Fact label={t("detail.modified")}>{date(a.lastModifiedDate)}</Fact>}
      </dl>
      {a.description && <div data-advisory-description className="flex max-w-[75ch] flex-col gap-3 text-sm leading-relaxed whitespace-pre-line">{paragraphs(a.description).map((p, i) => <p key={i}>{p}</p>)}</div>}
      <dl className="grid max-w-[75ch] grid-cols-[minmax(0,auto)_minmax(0,1fr)] gap-x-4 gap-y-2 text-sm">
        {cvss && cvssShown(cvss.v3Score, cvss.v3Vector) && <><dt className="text-muted-foreground">{t("detail.cvss3")}</dt><dd className="flex min-w-0 flex-col"><span className="font-medium">{cvssShown(cvss.v3Score) ? format.number(cvss.v3Score!, { minimumFractionDigits: 1, maximumFractionDigits: 1 }) : "–"}</span>{cvss.v3Vector && <code className="font-mono text-xs break-all text-muted-foreground">{cvss.v3Vector}</code>}</dd></>}
        {cvss && cvssShown(cvss.v2Score, cvss.v2Vector) && <><dt className="text-muted-foreground">{t("detail.cvss2")}</dt><dd className="flex min-w-0 flex-col"><span className="font-medium">{cvssShown(cvss.v2Score) ? format.number(cvss.v2Score!, { minimumFractionDigits: 1, maximumFractionDigits: 1 }) : "–"}</span>{cvss.v2Vector && <code className="font-mono text-xs break-all text-muted-foreground">{cvss.v2Vector}</code>}</dd></>}
        <dt className="text-muted-foreground">{t("kev")}</dt><dd className="font-medium">{a.kev === undefined ? t("unknownIntel") : t(a.kev ? "detail.yes" : "detail.no")}</dd>
        <dt className="text-muted-foreground">{t("epss")}</dt><dd className="font-medium">{a.epss === undefined ? t("unknownIntel") : format.number(a.epss, { style: "percent", maximumFractionDigits: 2 })}</dd>
      </dl>
      <p className="max-w-[75ch] text-xs text-muted-foreground" title={a.sourceOccurrence.imageId}>{t("detail.source", { host: hosts.get(representative.hostId)?.name ?? representative.hostId, image: sourceImage || shortImageId(a.sourceOccurrence.imageId), package: a.sourceOccurrence.package })}</p>
      {!!a.references?.length && <References references={a.references} />}
    </section>}
    {!data.hosts.length && <p>{t("detail.noHosts")}</p>}
    {data.hosts.map((h) => <section key={h.hostId} className="flex min-w-0 flex-col gap-3" aria-label={hosts.get(h.hostId)?.name ?? h.hostId}>
      <h3 className="font-semibold">{hosts.get(h.hostId)?.name ?? h.hostId}</h3>
      {!h.detail || h.code ? <Alert><AlertDescription>{t("detail.hostUnknown")}</AlertDescription></Alert> : <CandidateChecks key={`${data.key}:${h.hostId}`} host={h.hostId} advisory={h.detail.occurrences[0]?.vulnerabilityId ?? ""}>
        {h.detail.usage.state === "unavailable" && <Alert><AlertDescription>{t("detail.usageUnavailable")}</AlertDescription></Alert>}
        {!h.detail.occurrences.length && <p className="text-sm text-muted-foreground">{t("detail.noOccurrences")}</p>}
        {h.detail.occurrences.map((o, ordinal) => {
          const key = occurrenceSelectionKey(selectionFor(h.hostId, o));
          // Unknown usage must not imply an empty set of consumers.
          return <AdvisoryOccurrence key={`${key}:${ordinal}`} hostId={h.hostId} occurrence={o} selected={selected === key} usageAvailable={h.detail!.usage.state === "ok"} />;
        })}
      </CandidateChecks>}
    </section>)}
  </div>;
}
