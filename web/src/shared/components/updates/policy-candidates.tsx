// Source: docklet-next/issues/680
// Revision: e962f0fe4ab031f8e375d54e9988de3f1c1e8209
// Retrieved: 2026-11-27
// License: Apache-2.0
// Deviations: Original minimum image age web consumer and regression coverage; age shown only for scheduled installs with a minimum age.

import { useQuery } from "@tanstack/react-query";
import { useFormatter, useTranslations } from "use-intl";
import type { StackUpdatePolicy } from "@/domain/stack-updates";
import { InfoHint } from "@/shared/components/info-hint";
import { useAdapter } from "@/data/use-adapter";

/** Shared candidate status for stack and standalone-container policies. */
export function PolicyCandidates({ policy, timeZone, compact = false }: { policy: StackUpdatePolicy; timeZone: string; compact?: boolean }) {
  const t = useTranslations("common.stackUpdates"), format = useFormatter(), adapter = useAdapter();
  const settings = useQuery({ queryKey: ["settings", "updates"], queryFn: () => adapter.getUpdateSettings!(), enabled: policy.mode === "scheduled" && !!adapter.getUpdateSettings });
  // An invalid stored value still gates scheduled installs at the hub.
  const days = settings.data?.minimumAgeDays ?? 0;
  const aged = policy.mode === "scheduled" && (days > 0 || Number.isNaN(days));
  const silent = compact ? policy.candidates.filter(candidate => candidate.notificationState === "not-requested") : [];
  const silentCandidates = [...new Set(silent.map(candidate => `${candidate.service}: ${candidate.version || candidate.imageRef}`))];
  const silentLabel = t("notification.not-requested");
  if (compact && !policy.candidates.length) return t("noCandidates");
  return <>
    {silentCandidates.length > 0 && <p className="flex flex-wrap items-center gap-1">
      {silentLabel}
      <InfoHint title={silentLabel}>{silentCandidates.join(", ")}</InfoHint>
    </p>}
    {policy.candidates.map((candidate) => {
      const hideNotification = compact && candidate.notificationState === "not-requested";
      const age = !aged ? undefined : !candidate.manifest ? t("ageUnknown")
        : candidate.eligibleAt ? t("waitsUntil", { date: format.dateTime(new Date(candidate.eligibleAt), { timeZone, dateStyle: "medium", timeStyle: "short" }) }) : undefined;
      if (hideNotification && !age) return null;
      return <p key={`${candidate.service}:${candidate.digest}`} className={compact ? "break-words" : undefined}>
        {candidate.service}: {candidate.version || candidate.imageRef}
        {!hideNotification && <> · {t(`notification.${candidate.notificationState}`)}</>}
        {age && <> · {age}</>}
      </p>;
    })}
  </>;
}
