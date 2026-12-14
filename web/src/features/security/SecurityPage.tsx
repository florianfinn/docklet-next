import { Activity, AlertTriangle, ChevronRight, Package, ScanSearch, Shield } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router";
import { useTranslations } from "use-intl";

import { scopedKey, wireKey } from "@/data/wire-catalogue";
import { IMAGE_ERROR_KEYS } from "@/data/wire-catalogue-errors";
import { useCapability } from "@/data/use-capability";
import { useActionRuns } from "@/data/live";
import { useScanAction } from "./use-scan-action";
import { ScanProgress } from "./ScanProgress";
import { useContainers, useSecurity, useStacks } from "@/data/queries";
import { isHostVisible } from "@/domain/hosts";
import { useMotionEnabled } from "@/shared/theme/use-design-tokens";
import { NAV_TAB, NAV_TABS_LIST } from "@/shared/components/nav-tabs";
import { EmptyState, PageHeader, QueryError } from "@/shared/components/page";
import { HelpTarget } from "@/shared/help/help-tooltip";
import { useHostScope } from "@/shared/hooks/use-host-scope";
import type { Finding } from "@/domain/model";
import { cn } from "@/shared/lib/utils";
import { Alert, AlertDescription } from "@/shared/ui/alert";
import { Button } from "@/shared/ui/button";
import { Card } from "@/shared/ui/card";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/shared/ui/collapsible";
import { Skeleton } from "@/shared/ui/skeleton";
import { Spinner } from "@/shared/ui/spinner";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/shared/ui/tabs";

import { ScanScheduleLink, ScanToggle } from "./ScanControls";
import { advisoryKey, decodeAdvisoryKey } from "@/data/vulnerability-advisory";
import { AdvisorySheet } from "./AdvisorySheet";
import { occurrenceSelectionKey } from "./advisory-selection";
import { weightOf } from "./severity";
import { FindingsTab, ImagesTab, OverviewTab } from "./SecurityTabs";
import { findingIdentity, identityKey, parseFindingScope, resolveScope, scopeParam } from "./finding-scope";

const TABS = [
  { id: "overview", icon: Activity },
  { id: "findings", icon: AlertTriangle },
  { id: "images", icon: Package },
] as const;

/** Tabs take the navigation look (nav-row): primary tint on hover, primary surface, edge and bar when active. */

function SecuritySkeleton() {
  return (
    <div aria-busy="true" className="flex flex-col gap-6">
      <Skeleton className="h-9 w-80 rounded-lg" />
      <div className="grid gap-8 lg:grid-cols-[1fr_1.5fr]">
        <Skeleton className="mx-auto h-[190px] w-full max-w-80 rounded-t-full" />
        <div className="flex flex-col gap-3">
          <Skeleton className="h-4 w-32" />
          <Skeleton className="h-44 rounded-xl" />
          <Skeleton className="h-10 rounded-lg" />
        </div>
      </div>
      <Skeleton className="h-24 rounded-xl" />
    </div>
  );
}

const occurrenceOf = (f: Finding) => occurrenceSelectionKey({ host: f.hostId, imageId: f.imageId ?? "", package: f.pkg, installed: f.installed, class: (f as { class?: string }).class ?? "", type: (f as { type?: string }).type ?? "" });

export default function SecurityPage() {
  const t = useTranslations("security");
  const errors = useTranslations("images.errors");
  const action = useScanAction();
  const scanCapability = useCapability("runScan");
  const enableCapability = useCapability("setScanEnabled");
  const security = useSecurity();
  const stacks = useStacks();
  const containers = useContainers();
  const hosts = useHostScope();
  const animate = useMotionEnabled();
  const runs = useActionRuns();
  const [params, setParams] = useSearchParams();
  const origin = useRef<HTMLElement | null>(null);
  const [highlight, setHighlight] = useState<string | null>(null);
  const findingsTab = useRef<HTMLButtonElement | null>(null);
  const tab = (["overview", "findings", "images"].includes(params.get("tab") ?? (params.has("finding") ? "findings" : "")) ? (params.get("tab") ?? "findings") : "overview") as "overview" | "findings" | "images";
  const scan = runs.find((r) => r.kind === "scan" && r.status === "running" && isHostVisible(hosts.selection, r.hostId ?? "0"));

  const data = useMemo(() => {
    const s = security.data;
    if (!s) return null;
    return {
      images: s.images.filter((i) => isHostVisible(hosts.selection, i.hostId)).sort((a, b) => weightOf(b) - weightOf(a)),
      findings: s.findings.filter((f) => isHostVisible(hosts.selection, f.hostId)),
      history: s.history.filter((r) => !r.hostId || isHostVisible(hosts.selection, r.hostId)),
    };
  }, [security.data, hosts.selection]);

  // Switching tabs ends a findings scope (`scope` URL parameter, see finding-scope.ts).
  const setTab = (v: string) => setParams((p) => { const next = new URLSearchParams(p); next.set("tab", v); if (v !== "findings") next.delete("scope"); return next; }, { replace: true });
  const clearScope = () => setParams((p) => { const next = new URLSearchParams(p); next.delete("scope"); return next; }, { replace: true });
  const scopeValue = tab === "findings" ? params.get("scope") : null;
  const resolved = useMemo(() => {
    const parsed = parseFindingScope(scopeValue);
    return parsed && security.data ? resolveScope(parsed, security.data.images, security.data.findings) : undefined;
  }, [scopeValue, security.data]);
  const urlFinding = params.get("finding");
  // An advisory link to a finding outside the scope ends it, so the linked row is never filtered away.
  let outside = false;
  if (resolved && urlFinding && data) {
    // Same target resolution as the findings table: encoded or legacy plain advisory id, optionally one occurrence.
    let advisory = urlFinding;
    try { advisory = decodeAdvisoryKey(urlFinding); } catch { /* Legacy plain advisory ids remain valid. */ }
    const occ = params.get("occ");
    const linked = data.findings.filter((f) => f.id === advisory && (!occ || occurrenceOf(f) === occ));
    outside = linked.length > 0 && !linked.some((f) => resolved.keys.has(identityKey(f.hostId, findingIdentity(f))));
  }
  const scope = outside ? undefined : resolved;
  useEffect(() => { if (outside) clearScope(); });

  const scopedUnavailable = security.data?.unavailable?.filter((h) => isHostVisible(hosts.selection, h.hostId)) ?? [];
  const unavailableIds = new Set(scopedUnavailable.map((h) => h.hostId));
  // Retained image rows can be present in a failed batch; fresh rows from a partial batch still count.
  const allUnavailable = !security.isError && !hosts.isPending && !hosts.isError && security.data?.enabled
    && hosts.visible.length > 0 && hosts.visible.every((host) => unavailableIds.has(host.id))
    && !data?.images.some((image) => !image.unavailable) && !data?.findings.length && !data?.history.length;
  const unavailable = scopedUnavailable.map(({ hostId, code }) => {
    const reason = wireKey(IMAGE_ERROR_KEYS, code);
    const host = hosts.byId.get(hostId)?.name ?? hostId;
    const detail = reason ? errors(scopedKey(reason, "images.errors."))
      : t(code === "vulnerability.read-timeout" ? "hostReadTimeout" : "hostReadFailed");
    return { hostId, description: `${t("hostUnavailable", { host })} ${detail}` };
  });
  const scanButton = (
    <HelpTarget topic="action.scan" side="bottom">
      <Button disabled={action.busy || !!scan || !security.data?.enabled || !scanCapability.available} title={scanCapability.reason} onClick={() => void action.start({ hostIds: hosts.selection })} className="group">
        {scan ? <Spinner data-icon="inline-start" /> : <ScanSearch data-icon="inline-start" className="tilt" />}
        {scan ? t("scanning") : t("scan")}
      </Button>
    </HelpTarget>
  );

  return (
    <>
      <PageHeader
        info
        title={t("title")}
        description={<>{t("description")} {t("separate")}</>}
        actions={
          <>
            {security.data && <ScanToggle enabled={security.data.enabled} />}
            {security.data?.enabled && <ScanScheduleLink schedule={security.data.schedule} enabled />}
            {!allUnavailable && scanButton}
          </>
        }
      />
      <ScanProgress selection={hosts.selection} />
      {action.note && <p role="status">{action.note}</p>}
      {action.error && <p role="alert" className="mb-3">{action.error}</p>}
      {!allUnavailable && unavailable.map(({ hostId, description }) => (
        <Alert key={hostId} className="mb-3"><AlertDescription>{description}</AlertDescription></Alert>
      ))}
      {security.isPending || hosts.isPending ? (
        <SecuritySkeleton />
      ) : security.isError ? (
        <QueryError error={security.error} onRetry={() => void security.refetch()} />
      ) : !security.data.enabled ? (
        <Card className="items-center gap-3 px-6 py-12 text-center">
          <Shield className="size-9 text-muted-foreground" />
          <h2 className="text-lg font-semibold">{t("off.title")}</h2>
          <p className="max-w-md text-sm text-muted-foreground">{t("off.body")}</p>
          <Button disabled={action.busy || !enableCapability.available || !scanCapability.available} title={enableCapability.reason ?? scanCapability.reason} onClick={() => void action.enable({ hostIds: hosts.selection }, true)}>{t("off.enable")}</Button>
        </Card>
      ) : allUnavailable ? (<>
        <section className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-dashed bg-card/40 p-4" aria-label={t("scanUnavailable")}>
          <div className="min-w-0">
            <h2 className="font-semibold">{t("scanUnavailable")}</h2>
            <ul className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
              {unavailable.map(({ hostId, description }) => <li key={hostId}>{description}</li>)}
            </ul>
          </div>
          {scanButton}
        </section>
        {/* Failed batches keep their known image rows marked unavailable; their diagnostics stay one disclosure away. */}
        {!!data?.images.length && <Collapsible className="mt-3" defaultOpen={tab === "images"}>
          <CollapsibleTrigger className="group flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground"><ChevronRight className="size-4 transition-transform group-data-[state=open]:rotate-90" aria-hidden />{t("retainedImages", { count: data.images.length })}</CollapsibleTrigger>
          <CollapsibleContent className="mt-3"><ImagesTab images={data.images} stacks={stacks.data ?? []} hosts={hosts.byId} containers={containers.data} /></CollapsibleContent>
        </Collapsible>}
      </>) : !data?.images.length ? (
        <EmptyState icon={<Shield />} title={t("empty.title")} description={t("empty.body")} />
      ) : (
        <Tabs value={tab} onValueChange={setTab}>
          <TabsList aria-label={t("tabsLabel")} className={cn("mb-4", NAV_TABS_LIST)}>
            {TABS.map(({ id, icon: Icon }) => (
              <TabsTrigger key={id} value={id} ref={id === "findings" ? findingsTab : undefined} data-active={tab === id} className={NAV_TAB}>
                <Icon aria-hidden /> {t(`tabs.${id}`)}
              </TabsTrigger>
            ))}
          </TabsList>
          <TabsContent value="overview">
            <OverviewTab
              {...data}
              stacks={stacks.isError ? [] : stacks.data ?? []}
              containers={containers.isError ? [] : containers.data}
              hosts={hosts.byId}
              animate={animate}
              onFocus={(id) => {
                setHighlight(id);
                setTab("findings");
              }}
              onImage={(next) => {
                setHighlight(null);
                setParams((p) => { const nextParams = new URLSearchParams(p); nextParams.set("tab", "findings"); nextParams.set("scope", scopeParam(next)); return nextParams; }, { replace: true });
                // The clicked row unmounts with the overview; keyboard focus continues on the findings tab.
                requestAnimationFrame(() => findingsTab.current?.focus());
              }}
            />
          </TabsContent>
          <TabsContent value="findings">
            <FindingsTab images={data.images} scope={scope} onClearScope={clearScope} findings={data.findings} hosts={hosts.byId} highlight={highlight} onOpen={(f, element) => {
              origin.current = element;
              setParams((current) => { const p = new URLSearchParams(current); p.set("finding", advisoryKey(f.id)); p.set("occ", occurrenceOf(f)); return p; });
            }} />
          </TabsContent>
          <TabsContent value="images">
            <ImagesTab images={data.images} stacks={stacks.data ?? []} hosts={hosts.byId} containers={containers.data} />
          </TabsContent>
        </Tabs>
      )}
      <AdvisorySheet finding={params.get("finding")} selected={params.get("occ")} hostIds={hosts.selection} hosts={hosts.byId} origin={origin} onClose={() => setParams((current) => { const p = new URLSearchParams(current); if (!p.has("tab")) p.set("tab", tab); p.delete("finding"); p.delete("occ"); return p; })} />
    </>
  );
}
