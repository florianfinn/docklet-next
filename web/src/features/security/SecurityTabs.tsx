import { splitInventoryId } from "@/data/http/inventory-mapping";
import { advisoryKey, decodeAdvisoryKey } from "@/data/vulnerability-advisory";
import { useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useTranslations } from "use-intl";

import { useAdapter } from "@/data/use-adapter";
import { useCapability } from "@/data/use-capability";
import { formatRelative } from "@/domain/format";
import { COLLATOR } from "@/domain/hosts";
import type { ContainerInfo, Finding, Host, ScannedImage, ScanRun, Severity, Stack } from "@/domain/model";
import { StatStrip } from "@/shared/component-set/stat-strip";
import { usePagedRows } from "@/shared/hooks/use-paged-rows";
import { HostChip } from "@/shared/components/host-chip";
import { ToneBadge } from "@/shared/components/tone";
import { Button } from "@/shared/ui/button";
import { activeFilters, applyColumnFilters, type ColumnFilter, type FilterValues } from "@/shared/lib/column-filter";
import type { SortState } from "@/shared/lib/table-sort";

import { occurrenceSelectionKey } from "./advisory-selection";
import { HelpTap } from "./HelpTap";
import { SecurityTable } from "./SecurityTable";
import { imageCoverage } from "./platform-coverage";
import { FINDING_GROUPS, IMAGE_GROUPS } from "./security-layout";

import { ScanTimeline, SevDot, ShareBar, TrendChart } from "./OverviewCharts";
import { SEVERITIES, totalOf } from "./severity";
import { findingIdentity, findingScopeHref, identityKey, imageIdentity, imageScopeOf, type FindingScope, type ResolvedScope } from "./finding-scope";
import { FixFirst, WorkloadStatusCard } from "./FixFirst";
import { workloadStatus } from "./workload-status";
import { WorkloadChip } from "./WorkloadChip";
import { workloadKey } from "@/domain/security-workloads";

/** Digest-only images (`repo@<none>`) read as "repo (untagged) · sha256:abcd…" instead of the raw placeholder. */
function imageDisplay(im: ScannedImage, t: ReturnType<typeof useTranslations<"security">>): { text: string; untagged: boolean } {
  if (!im.ref.endsWith("@<none>")) return { text: im.ref, untagged: false };
  let digest = "";
  try { digest = im.id ? splitInventoryId(im.id)[1].replace(/^(sha256:)?(.{8}).*$/, "$1$2…") : ""; } catch { /* label without digest */ }
  const repository = im.ref.slice(0, -"@<none>".length);
  return { text: t("workload.untagged", { repository: repository || "–", digest: digest || "–" }), untagged: true };
}

interface Data {
  images: ScannedImage[];
  findings: Finding[];
  history: ScanRun[];
  stacks: Stack[];
  hosts: Map<string, Host>;
}

const short = (ref: string) => ref.split("/").pop() ?? ref;

export function OverviewTab({ images: allImages, findings: allFindings, history, hosts, stacks, containers, animate, onFocus, onImage }: Data & { containers?: readonly ContainerInfo[]; animate: boolean; onFocus: (id: string) => void; onImage?: (scope: FindingScope) => void }) {
  const t = useTranslations("security");
  const adapter = useAdapter();
  const read = useCapability("getScanSettings");
  const settings = useQuery({ queryKey: ["settings", "scans"], queryFn: () => adapter.getScanSettings!(), enabled: read.available && !!adapter.getScanSettings });
  const ignoreUnfixed = read.available && adapter.getScanSettings && settings.isSuccess ? settings.data.ignoreUnfixed : undefined;
  const images = useMemo(() => allImages.filter((i) => !i.unavailable && i.scannedAt), [allImages]);
  const findings = useMemo(() => {
    // A malformed inventory id contributes no readable findings instead of failing the overview.
    const readable = new Set(images.flatMap((image) => {
      if (!image.id) return [JSON.stringify([image.hostId, image.ref])];
      try { return [JSON.stringify([image.hostId, splitInventoryId(image.id)[1]])]; } catch { return []; }
    }));
    return allFindings.filter((finding) => readable.has(JSON.stringify([finding.hostId, finding.imageId ?? finding.image])));
  }, [images, allFindings]);
  const status = useMemo(() => workloadStatus(allImages, allFindings, hosts), [allImages, allFindings, hosts]);
  const fixable = findings.filter((f) => f.fixedIn).length;
  const top = useMemo(() => [...findings].sort((a, b) => (b.risk ?? b.cvss) - (a.risk ?? a.cvss)).slice(0, 6), [findings]);
  const totals = SEVERITIES.map((s) => ({ key: s.key, label: t(`severities.${s.key}`), color: s.color, n: images.reduce((n, i) => n + (i.counts[s.key] ?? 0), 0) }));
  const usage = (u: ScannedImage["usage"]) => images.filter((i) => i.usage === u && totalOf(i) > 0).length;
  const max = Math.max(1, ...images.map(totalOf));
  const multiHost = new Set(images.map((i) => i.hostId)).size > 1;
  // Findings match by host and scan image identity, never by display name alone.
  const imageScope = (im: ScannedImage): FindingScope | undefined => {
    const scope = imageScopeOf(im);
    return scope?.kind === "image" && findings.some((f) => f.hostId === im.hostId && findingIdentity(f) === scope.image) ? scope : undefined;
  };
  if (allImages.length && !images.length) return <p role="status">{t(allImages.some((i) => i.unavailable) ? "scanUnavailable" : "notScanned")}</p>;
  return (
    <div className="flex flex-col gap-6">
      <section className="grid items-center gap-8 py-2 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.5fr)]">
        <div className="min-w-0"><WorkloadStatusCard status={status} /><FixFirst ranked={status.ranked} stacks={stacks} containers={containers} hosts={hosts} /></div>
        <div className="flex flex-col gap-4">
          <div className="flex items-baseline justify-between">
            <h3 className="text-sm font-medium">{t("trend.title")}</h3>
            <span className="text-xs text-muted-foreground">{t("trend.runs", { count: history.length })}</span>
          </div>
          <TrendChart history={history} hosts={hosts} animate={animate} />
          <ScanTimeline history={history} hosts={hosts} />
          <div className="grid gap-4 md:grid-cols-2">
            <div>
              <h4 className="mb-2 text-sm text-muted-foreground">{t("share.severity")}</h4>
              <ShareBar parts={totals} />
            </div>
            <div>
              <h4 className="mb-2 text-sm text-muted-foreground">{t("share.exposure")}</h4>
              <ShareBar
                parts={[
                  { key: "running", label: t("share.running"), color: "var(--primary)", n: usage("running") },
                  { key: "stopped", label: t("share.stopped"), color: "color-mix(in oklch, var(--primary) 50%, transparent)", n: usage("stopped") },
                  { key: "unused", label: t("share.unused"), color: "color-mix(in oklch, var(--muted-foreground) 40%, transparent)", n: usage("unused") },
                ]}
              />
            </div>
          </div>
        </div>
      </section>
      <StatStrip
        className="mb-0"
        items={[
          { label: t("strip.critical"), value: totals[0]?.n ?? 0, tone: "err" },
          { label: t("strip.high"), value: totals[1]?.n ?? 0, tone: "orange" },
          { label: t(ignoreUnfixed === true ? "strip.reported" : "strip.fixable"), value: ignoreUnfixed === true ? findings.length : fixable, sub: ignoreUnfixed === true
            ? <>{t("strip.onlyFixable")} <Link to="/settings/security" className="underline underline-offset-2">{t("strip.scanSettings")}</Link></>
            : ignoreUnfixed === false ? t("strip.fixableSub", { total: findings.length }) : undefined },
          { label: t("strip.images"), value: t("strip.imagesValue", { count: images.length, total: allImages.filter((i) => !i.unavailable).length }), sub: images[0] ? formatRelative(images[0].scannedAt) : undefined },
        ]}
      />
      <div className="grid grid-cols-1 gap-10 lg:grid-cols-2">
        <section>
          <h3 className="mb-3 text-sm font-medium">{t("top")}</h3>
          <ol>
            {top.map((f, i) => (
              <li key={`${f.hostId}:${f.imageId ?? f.image}:${f.id}:${f.pkg}:${f.installed}:${i}`} className="border-t border-border/50 first:border-0">
                <button type="button" onClick={() => onFocus(f.id)} className="group flex w-full items-center gap-3 rounded-lg px-2 py-2.5 text-left transition-colors hover:bg-muted">
                  <span className="w-4 text-xs text-muted-foreground">{i + 1}</span>
                  <span className="min-w-0 flex-1">
                    <span className="flex items-center gap-2">
                      <SevDot color={SEVERITIES.find((s) => s.key === f.severity)?.color ?? ""} />
                      <span className="font-mono text-sm">{f.id}</span>
                    </span>
                    <span className="block truncate font-mono text-xs text-muted-foreground">
                      {f.pkg} → {f.fixedIn ?? t("noFix")} · {short(f.image)}
                    </span>
                  </span>
                  <b className="tabular">{f.cvss.toFixed(1)}</b>
                </button>
              </li>
            ))}
          </ol>
        </section>
        <section>
          <h3 className="mb-3 text-sm font-medium">{t("perImage")}</h3>
          <ul>
            {images.map((im) => {
              const scope = onImage && totalOf(im) > 0 ? imageScope(im) : undefined;
              const hostName = hosts.get(im.hostId)?.name ?? im.hostId;
              const label = imageDisplay(im, t);
              const workloads = im.workloads ?? [];
              const body = <>
                <span className="flex items-center gap-2">
                  <span data-untagged={label.untagged || undefined} className="min-w-0 flex-1 truncate font-mono text-xs data-[untagged]:text-muted-foreground" title={im.ref}>{label.text}</span>
                  <b className="text-sm tabular">{totalOf(im)}</b>
                </span>
                <span className="mt-1.5 flex h-1.5 gap-0.5" style={{ width: `${Math.max(6, (totalOf(im) / max) * 100)}%` }}>
                  {SEVERITIES.map((s) => (im.counts[s.key] ? <span key={s.key} className="rounded-full" style={{ flexGrow: im.counts[s.key], background: s.color }} /> : null))}
                </span>
              </>;
              return (
                <li key={`${im.hostId}:${im.id ?? im.ref}`} className="border-t border-border/50 first:border-0">
                  {scope
                    ? <button type="button" onClick={() => onImage?.(scope)} aria-label={t("imageScope.open", { image: label.text, host: hostName, count: totalOf(im) })} className="block w-full rounded-lg px-2 pt-2.5 pb-1.5 text-left transition-colors hover:bg-muted">{body}</button>
                    : <div className="px-2 pt-2.5 pb-1.5">{body}</div>}
                  <div data-slot="image-workloads" className="flex flex-wrap items-center gap-1.5 px-2 pb-2.5">
                    {workloads.map((w) => <WorkloadChip key={workloadKey(w)} workload={w} />)}
                    {!workloads.length && im.usage === "unused" && <span className="text-xs text-muted-foreground">{t("workload.unused")}</span>}
                    {multiHost && <span className="text-xs text-muted-foreground">{hostName}</span>}
                  </div>
                </li>
              );
            })}
          </ul>
        </section>
      </div>
    </div>
  );
}

type FindingKey = "id" | "severity" | "pkg" | "installed" | "fixed" | "image" | "host" | "cvss" | "risk" | "epss";
type ImageKey = "image" | "stack" | "host" | "usage" | Severity | "scanned";

const FINDING_COLUMNS: FindingKey[] = ["id", "severity", "pkg", "installed", "fixed", "image", "host", "cvss", "risk", "epss"];
const SEV_RANK: Record<Severity, number> = { critical: 4, high: 3, medium: 2, low: 1, unknown: 0 };
const DAY = 86_400_000;

/** Sort state of one table: a click on the active column flips it, another column starts with its natural direction. */
function useTableSort<K extends string>(initial: SortState<K>, descFirst: readonly K[]) {
  const [sort, setSort] = useState(initial);
  const onSort = (key: K) => setSort((s) => (s.key === key ? { key, dir: s.dir === "asc" ? "desc" : "asc" } : { key, dir: descFirst.includes(key) ? "desc" : "asc" }));
  return [sort, onSort] as const;
}

const byValue = <T,>(rows: T[], dir: SortState<string>["dir"], value: (r: T) => string | number) =>
  rows.toSorted((a, b) => {
    const va = value(a);
    const vb = value(b);
    const c = typeof va === "number" && typeof vb === "number" ? va - vb : COLLATOR.compare(String(va), String(vb));
    return dir === "asc" ? c : -c;
  });

// JSON preserves boundaries when image names or package versions contain separators; class and type tell an OS
// package from a language package with the same name and version (the occurrence identity of the advisory sheet).
const findingOccurrence = (f: Finding) => JSON.stringify([f.hostId, f.imageId ?? f.image, f.id, f.pkg, f.installed, (f as { class?: string }).class ?? "", (f as { type?: string }).type ?? ""]);

const worst = (i: ScannedImage) => SEVERITIES.find((s) => (i.counts[s.key] ?? 0) > 0)?.color ?? "var(--border)";

const NO_IMAGES: ScannedImage[] = [];

export function FindingsTab({ findings: allFindings, images = NO_IMAGES, hosts, highlight, scope, onClearScope, onOpen }: Pick<Data, "findings" | "hosts"> & { images?: ScannedImage[] } & { highlight: string | null; scope?: ResolvedScope; onClearScope?: () => void; onOpen?: (finding: Finding, element: HTMLElement) => void }) {
  const t = useTranslations("security");
  const tf = useTranslations("common.columnFilters");
  const workloads = useMemo(() => new Map(images.map((image) => [identityKey(image.hostId, imageIdentity(image) ?? ""), image.workloads ?? []])), [images]);
  const findings = useMemo(() => scope ? allFindings.filter((f) => scope.keys.has(identityKey(f.hostId, findingIdentity(f)))) : allFindings, [allFindings, scope]);
  const [values, setValues] = useState<FilterValues>({});
  const [sort, onSort] = useTableSort<FindingKey>({ key: "risk", dir: "desc" }, ["cvss", "severity", "risk", "epss"]);
  const filters = useMemo<ColumnFilter<Finding>[]>(() => {
    const images = [...new Set(findings.map((f) => short(f.image)))].sort(COLLATOR.compare);
    const hostIds = [...new Set(findings.map((f) => f.hostId))];
    return [
      { id: "id", kind: "text", text: (f) => `${f.id} ${f.title}` },
      { id: "severity", kind: "choice", options: SEVERITIES.map((s) => ({ value: s.key, label: t(`severities.${s.key}`) })), match: (f, v) => f.severity === v },
      { id: "pkg", kind: "text", text: (f) => f.pkg },
      { id: "installed", kind: "text", text: (f) => f.installed },
      { id: "fixed", kind: "choice", options: [{ value: "yes", label: t("filters.withFix") }, { value: "no", label: t("filters.withoutFix") }], match: (f, v) => (v === "yes") === !!f.fixedIn },
      { id: "image", kind: "choice", options: images.map((i) => ({ value: i, label: i })), match: (f, v) => short(f.image) === v },
      { id: "host", kind: "choice", options: hostIds.map((h) => ({ value: h, label: hosts.get(h)?.name ?? h })), match: (f, v) => f.hostId === v },
      { id: "cvss", kind: "choice", options: ["9", "7", "4"].map((v) => ({ value: v, label: t("filters.cvssMin", { value: `${v},0` }) })), match: (f, v) => f.cvss >= Number(v) },
    ];
  }, [findings, hosts, t]);
  const ordered = useMemo(() => {
    const value = (f: Finding, key: FindingKey): string | number =>
      key === "risk" ? (f.risk ?? f.cvss) : key === "epss" ? (f.epss ?? -1) : key === "severity" ? SEV_RANK[f.severity] : key === "cvss" ? f.cvss : key === "fixed" ? (f.fixedIn ?? "") : key === "image" ? short(f.image) : key === "host" ? (hosts.get(f.hostId)?.name ?? f.hostId) : f[key];
    return byValue(findings, sort.dir, (f) => value(f, sort.key));
  }, [findings, sort, hosts]);
  const rows = useMemo(() => {
    const occurrences = new Map<string, number>();
    return applyColumnFilters(ordered, filters, values).map((finding) => {
      const key = findingOccurrence(finding);
      const ordinal = occurrences.get(key) ?? 0;
      occurrences.set(key, ordinal + 1);
      return { key, finding, ordinal };
    });
  }, [ordered, filters, values]);
  const [params] = useSearchParams();
  const urlFinding = params.get("finding");
  const urlOccurrence = params.get("occ");
  let advisory = urlFinding;
  if (urlFinding) { try { advisory = decodeAdvisoryKey(urlFinding); } catch { /* Legacy plain advisory ids remain valid. */ } }
  const source = urlFinding ? JSON.stringify(["url", urlFinding, urlOccurrence]) : highlight;
  const match = urlFinding || highlight ? ordered.find((f) => urlFinding
    ? f.id === advisory && (!urlOccurrence || occurrenceSelectionKey({ host: f.hostId, imageId: f.imageId ?? "", package: f.pkg, installed: f.installed, class: (f as { class?: string }).class ?? "", type: (f as { type?: string }).type ?? "" }) === urlOccurrence)
    : findingOccurrence(f) === highlight || f.id === highlight) : undefined;
  // Resolve advisory links once; retain the occurrence across sort/filter and sheet dismissal.
  // A closed sheet keeps its row as target until the overview names another finding.
  const [target, setTarget] = useState(() => ({ source, key: match ? findingOccurrence(match) : undefined, fromUrl: !!urlFinding, highlight }));
  const dismissed = target.fromUrl && !urlFinding && highlight === target.highlight;
  const sameTarget = target.source === source || dismissed;
  const targetKey = sameTarget && target.key ? target.key : match ? findingOccurrence(match) : source ?? undefined;
  if ((!sameTarget || (!target.key && match))) setTarget({ source, key: match ? findingOccurrence(match) : undefined, fromUrl: !!urlFinding, highlight });
  const paging = usePagedRows(rows, 100, { targetKey, resetKey: JSON.stringify([sort, values]) });
  // Only a finding that exists but is excluded by the filters is "hidden"; a fixed, removed or not yet loaded one is not.
  const targetFiltered = paging.targetHidden && targetKey !== undefined && ordered.some((f) => findingOccurrence(f) === targetKey);
  const columns = FINDING_COLUMNS.map((c) => ({ id: c, label: t(`columns.${c}`) }));
  const visibleRows = paging.visible.map(({ finding: f, key, ordinal }) => {
    const sev = SEVERITIES.find((s) => s.key === f.severity);
    const text = {
      id: f.id + (f.knownExploited ? t("kev") : ""), severity: t(`severities.${f.severity}`),
      pkg: f.pkg, installed: f.installed, fixed: f.fixedIn ?? t("noFix"), image: f.image,
      host: hosts.get(f.hostId)?.name ?? "", cvss: f.cvss.toFixed(1),
      risk: f.risk?.toFixed(1) ?? "–", epss: f.epss === undefined ? "–" : `${(f.epss * 100).toFixed(2)}%`,
    };
    return {
      maxCellLength: Math.max(...Object.values(text).map((cell) => cell.length)),
      id: `${key}:${ordinal}`,
      selected: targetKey === key && ordinal === 0,
      advisoryKey: advisoryKey(f.id),
      onOpen: onOpen ? (element: HTMLElement) => onOpen(f, element) : undefined,
      color: sev?.color ?? "var(--border)",
      workloads: <div className="flex min-w-0 flex-wrap gap-1">{(workloads.get(identityKey(f.hostId, findingIdentity(f))) ?? []).map((w) => <WorkloadChip key={workloadKey(w)} workload={w} />)}</div>,
      cells: {
        id: <span className="font-mono" title={f.title}>{f.id}{f.knownExploited && <ToneBadge tone="err">{t("kev")}</ToneBadge>}</span>,
        severity: <ToneBadge tone={sev?.tone ?? "gray"}>{text.severity}</ToneBadge>,
        pkg: <span className="font-mono">{text.pkg}</span>,
        installed: <span className="font-mono text-muted-foreground">{text.installed}</span>,
        fixed: <span className="font-mono">{text.fixed}</span>,
        image: <Link className="font-mono underline underline-offset-4" to={findingScopeHref({ kind: "image", hostId: f.hostId, image: findingIdentity(f) })}>{text.image}</Link>,
        host: <HostChip host={hosts.get(f.hostId)} />,
        cvss: <span className="font-semibold tabular">{text.cvss}</span>,
        risk: <span className="tabular" title={f.risk === undefined ? t("unknownIntel") : undefined}>{text.risk}</span>,
        epss: <span className="tabular">{text.epss}</span>,
      },
    };
  });
  const findingsKey = JSON.stringify([FINDING_COLUMNS, rows.length, Math.max(0, ...visibleRows.map((row) => row.maxCellLength))]);
  return (
    <div className="flex flex-col gap-2">
    {scope && <div data-slot="image-scope" className="flex flex-wrap items-center gap-2 px-1 text-sm">
      <span>{scope.workload ? t("workload.scope", { name: scope.label }) : t("imageScope.label", { image: scope.label, host: hosts.get(scope.hostId ?? "")?.name ?? scope.hostId ?? "" })}</span>
      <Button type="button" variant="outline" size="sm" onClick={onClearScope}><X data-icon="inline-start" />{t("imageScope.clear")}</Button>
    </div>}
    <SecurityTable
      label={t("tabs.findings")}
      fitKey={findingsKey}
      compactFacts
      condensed={FINDING_GROUPS}
      rows={visibleRows}
      paging={paging}
      targetHidden={targetFiltered}
      columns={columns}
      filters={filters}
      values={values}
      setValues={setValues}
      sort={sort}
      onSort={onSort}
      summary={{ shown: rows.length, total: findings.length, noun: t("filters.findings"), nounOf: t("filters.findingsOf") }}
      empty={activeFilters(values) ? tf("empty") : t("noFindings")}
    />
    </div>
  );
}

const NO_CONTAINERS: readonly ContainerInfo[] = [];

export function ImagesTab({ images, stacks, hosts, containers = NO_CONTAINERS }: Pick<Data, "images" | "stacks" | "hosts"> & { containers?: readonly ContainerInfo[] }) {
  const t = useTranslations("security");
  const imagesKey = useMemo(() => JSON.stringify([images, stacks.map((s) => s.name), [...hosts.values()].map((h) => h.name), containers.map((c) => [c.name, c.imagePlatform])]), [images, stacks, hosts, containers]);
  const tf = useTranslations("common.columnFilters");
  const [values, setValues] = useState<FilterValues>({});
  const [sort, onSort] = useTableSort<ImageKey>({ key: "critical", dir: "desc" }, ["critical", "high", "medium", "low", "scanned"]);
  const [now] = useState(() => Date.now());
  const stackName = (id?: string) => stacks.find((s) => s.id === id)?.name;
  const filters = useMemo<ColumnFilter<ScannedImage>[]>(() => {
    const stackIds = [...new Set(images.map((i) => i.stackId ?? ""))];
    const hostIds = [...new Set(images.map((i) => i.hostId))];
    const name = (id?: string) => stacks.find((s) => s.id === id)?.name;
    return [
      { id: "image", kind: "text", text: (i) => i.ref },
      { id: "stack", kind: "choice", options: stackIds.map((id) => ({ value: id || "-", label: id ? (name(id) ?? id) : t("filters.noStack") })), match: (i, v) => (i.stackId ?? "-") === v },
      { id: "host", kind: "choice", options: hostIds.map((h) => ({ value: h, label: hosts.get(h)?.name ?? h })), match: (i, v) => i.hostId === v },
      { id: "usage", kind: "choice", options: (["running", "stopped", "unused"] as const).map((u) => ({ value: u, label: t(`usage.${u}`) })), match: (i, v) => i.usage === v },
      ...SEVERITIES.map(
        (s): ColumnFilter<ScannedImage> => ({ id: s.key, kind: "choice", options: [{ value: "some", label: t("filters.withFindings") }, { value: "none", label: t("filters.none") }], match: (i, v) => (v === "some") === (i.counts[s.key] ?? 0) > 0 }),
      ),
      { id: "scanned", kind: "choice", options: [{ value: "1", label: t("filters.recent24") }, { value: "7", label: t("filters.recent7") }, { value: "older", label: t("filters.older7") }], match: (i, v) => (v === "older" ? now - Date.parse(i.scannedAt) > 7 * DAY : now - Date.parse(i.scannedAt) <= Number(v) * DAY) },
    ];
  }, [images, stacks, hosts, now, t]);
  const value = (i: ScannedImage, key: ImageKey): string | number =>
    key === "image" ? i.ref : key === "stack" ? (stackName(i.stackId) ?? "") : key === "host" ? (hosts.get(i.hostId)?.name ?? i.hostId) : key === "usage" ? t(`usage.${i.usage}`) : key === "scanned" ? Date.parse(i.scannedAt) : i.counts[key] ?? 0;
  const rows = byValue(applyColumnFilters(images, filters, values), sort.dir, (i) => value(i, sort.key));
  const columns: { id: ImageKey; label: string; short?: string }[] = [
    { id: "image", label: t("columns.image") },
    { id: "stack", label: t("columns.stack") },
    { id: "host", label: t("columns.host") },
    { id: "usage", label: t("columns.usage") },
    ...SEVERITIES.map((s) => ({ id: s.key, label: t(`severities.${s.key}`), short: t(`severities.${s.key}`).slice(0, 1) })),
    { id: "scanned", label: t("columns.scanned") },
  ];
  return (
    <SecurityTable
      label={t("tabs.images")}
      fitKey={imagesKey}
      condensed={IMAGE_GROUPS}
      rows={rows.map((im) => {
        const stack = stacks.find((s) => s.id === im.stackId);
        const coverage = imageCoverage(im, containers);
        return {
          id: `${im.hostId}:${im.id ?? im.ref}`,
          color: worst(im),
          cells: {
            image: <><div className="font-mono">{im.ref}</div>{im.platform && <div className="flex items-center gap-1 text-muted-foreground">{t("scannedPlatform", { platform: im.platform })}<HelpTap label={t("platformHelp")} help={t("notCovered")} /></div>}
              {coverage["not-covered"].length > 0 && <div className="text-warning">{t("coverage.notCovered", { names: coverage["not-covered"].join(", ") })}</div>}
              {coverage.unknown.length > 0 && <div className="text-muted-foreground">{t("coverage.unknown", { names: coverage.unknown.join(", ") })}</div>}</>,
            stack: stack ? <Link to={`/stacks/${stack.id}`} className="text-primary-text hover:underline">{stack.name}</Link> : "–",
            host: <HostChip host={hosts.get(im.hostId)} />,
            usage: t(`usage.${im.usage}`),
            ...Object.fromEntries(SEVERITIES.map((s) => [s.key, <ToneBadge key={s.key} tone={im.counts[s.key] ? s.tone : "gray"} className="min-w-8 justify-center">{im.unavailable || !im.scannedAt ? "–" : im.counts[s.key] ?? 0}</ToneBadge>])) as Record<Severity, React.ReactNode>,
            scanned: <span className="text-muted-foreground">{im.unavailable ? t("scanUnavailable") : !im.scannedAt ? t("notScanned") : formatRelative(im.scannedAt)}</span>,
          },
        };
      })}
      columns={columns}
      filters={filters}
      values={values}
      setValues={setValues}
      sort={sort}
      onSort={onSort}
      summary={{ shown: rows.length, total: images.length, noun: t("filters.images"), nounOf: t("filters.images") }}
      empty={tf("empty")}
    />
  );
}
