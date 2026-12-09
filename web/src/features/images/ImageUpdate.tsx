// Source: docklet-next/docs/design/images-updates.md
// Revision: 4b115b750db13ed0934695adb071d6d4eb374310
// Retrieved: 2026-10-25
// License: Apache-2.0
// Deviations: Original production image and registry UI implementation for issue #230; #747 non-interactive rebuild advice badge.

import { useTranslations } from "use-intl";
import { formatDateTime } from "@/domain/format";
import type { DockerImage } from "@/domain/images";
import { RebuildAdviceDetails } from "@/shared/components/updates/rebuild-advice-details";
import { UPDATE_ICON, UPDATE_TONE } from "@/shared/components/updates/update-visuals";
import { ToneBadge } from "@/shared/components/tone";
import { useImageError } from "./use-image-error";

/** Read-only executor observation: unknown and failed checks never become current. */
export function ImageUpdate({ image, detail = false, onNavigate }: { image: DockerImage; detail?: boolean; onNavigate?: () => void }) {
  const t = useTranslations("images.observation"), updates = useTranslations("common.updates"), error = useImageError();
  const update = image.updateObservation;
  if (!update) return null;
  const advice = update.state === "local" ? update.rebuildAdvice : undefined;
  // The advice opens nothing itself: a plain badge in the chip's tone, icon and label, with a
  // default cursor also inside a clickable image row (#747).
  const AdviceIcon = UPDATE_ICON["local-advice"];
  return <div className="flex flex-col gap-1 text-xs" data-image-update={update.state}>
    {advice ? <ToneBadge tone={UPDATE_TONE["local-advice"]} className="cursor-default"><AdviceIcon aria-hidden />{updates("rebuildAdvice.title")}</ToneBadge> : <ToneBadge tone={update.state === "current" ? "ok" : update.state === "version" || update.state === "rebuild" ? "warn" : "gray"}>{t(update.state)}</ToneBadge>}
    {detail && <>
      {update.currentVersion && <span>{t("currentVersion", { version: update.currentVersion })}</span>}
      {update.candidateVersion && <span>{t("candidateVersion", { version: update.candidateVersion })}</span>}
      {update.checkedAt && <span>{t("checkedAt", { time: formatDateTime(update.checkedAt) })}</span>}
      {advice && <RebuildAdviceDetails hostId={image.hostId} advice={advice} stale={image.inventory?.stale} onNavigate={onNavigate} />}
      {update.code && <span>{error(update.code)}</span>}
    </>}
  </div>;
}
