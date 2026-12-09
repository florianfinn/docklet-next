// Source: docklet-next/docs/design/local-image-rebuild-hints.md
// Revision: eb71e97b06087e5fc80b4fe82b820e87c0810631
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original read-only rebuild advice facts and guidance; #747 guidance waits for a pending source.

import { useStacks } from "@/data/queries";
import { RebuildDeployButton } from "./rebuild-deploy";
import { Link } from "react-router";
import { useTranslations } from "use-intl";

import { useCapability } from "@/data/use-capability";
import { formatInstant } from "@/domain/format";
import type { RebuildAdvice } from "@/domain/model";
import { composeRebuildCommands } from "@/domain/rebuild-advice";
import { ToneBadge } from "../tone";

/** `sourcePending`: the Compose mapping is still being read, so neither commands nor guidance show yet. */
export function RebuildAdviceDetails({ advice, hostId, stale, sourcePending, onNavigate }: { advice: RebuildAdvice; hostId?: string; stale?: boolean; sourcePending?: boolean; onNavigate?: () => void }) {
  const t = useTranslations("common.updates.rebuildAdvice");
  const security = useTranslations("security");
  const canReadSecurity = useCapability("getSecurity").available;
  const { compose } = advice;
  const stacks = useStacks(!sourcePending && compose?.source === "build");
  // Compose identity is host-scoped; project paths may differ under a path mapping.
  const matches = compose?.source === "build" && hostId ? stacks.data?.filter(stack => !stack.runtimeOnly && stack.hostId === hostId && (stack.composeName ?? stack.name) === compose.project) ?? [] : [];
  const commands = !stale && compose ? composeRebuildCommands(compose) : [];
  const severity = advice.highestSeverity.toLowerCase() as Lowercase<RebuildAdvice["highestSeverity"]>;
  return (
    <div className="flex min-w-0 flex-col gap-2 p-4 text-xs">
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 gap-y-1">
        <dt>{t("findings")}</dt><dd>{t("count", { count: advice.findingCount })}</dd>
        <dt>{t("severity")}</dt>
        <dd className="flex flex-wrap items-center gap-2">
          {security(`severities.${severity}`)}
          {advice.knownExploited && <ToneBadge tone="warn">{t("kev")}</ToneBadge>}
        </dd>
        <dt>{t("scanTime")}</dt><dd><time dateTime={advice.scannedAt}>{formatInstant(advice.scannedAt)}</time></dd>
        {advice.imageCreated && <>
          <dt>{t("creationTime")}</dt><dd><time dateTime={advice.imageCreated}>{formatInstant(advice.imageCreated)}</time></dd>
        </>}
      </dl>
      {sourcePending ? null : commands.length ? <>
        <p>{t("runOnHost")}</p>
        <pre tabIndex={0} aria-label={t("runOnHost")} className="overflow-x-auto rounded-md bg-muted p-2 text-[11px] outline-none focus-visible:ring-2 focus-visible:ring-ring"><code>{commands.join("\n")}</code></pre>
      </> : <p>{compose?.source === "image" ? t("image") : compose?.source === "external" ? t("external", { project: compose.project, service: compose.service }) : t("generic")}</p>}
      {!stale && !sourcePending && matches.length === 1 && <RebuildDeployButton stack={matches[0]!} />}
      {canReadSecurity && <Link className="self-start text-primary-text underline underline-offset-4" to="/security?tab=images" onClick={onNavigate}>{t("security")}</Link>}
    </div>
  );
}
