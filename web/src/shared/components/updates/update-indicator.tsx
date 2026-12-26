import { useTranslations } from "use-intl";

import type { Service, UpdateGaps, UpdateInfo } from "@/domain/model";
import { summarizeUpdates, withProjectPending } from "@/domain/updates";

import { InteractiveHoverCard } from "../interactive-hover-card";
import { StackUpdateChip, StackUpdatePanel, UpdateChip, UpdatePanel, type UpdateActions } from "./update-panel";
import type { UpdateTimes } from "./update-times";
import { StackUpdateRefusal, useStackUpdateRefusal } from "./stack-binding-notice";
import { useStackUpdateLabel, useUpdateCopy } from "./update-visuals";

/** Update chip with a rich, keyboard-reachable hover card for one image. */
export function UpdateIndicator({ name, update, actions, side }: { name: string; update: UpdateInfo; actions?: UpdateActions; side?: "top" | "bottom" | "left" | "right" }) {
  const t = useTranslations("common.updates");
  const copy = useUpdateCopy()(update);
  return (
    <InteractiveHoverCard label={t("triggerLabel", { name, state: copy.title })} side={side} content={<UpdatePanel update={update} actions={actions} />}>
      <UpdateChip update={update} />
    </InteractiveHoverCard>
  );
}

function RefusalAwarePanel({ stackId, services, actions, ...props }: { stackId: string; services: Pick<Service, "name" | "update">[]; actions?: UpdateActions; times?: UpdateTimes; gaps?: UpdateGaps }) {
  const t = useTranslations("common.updates"), refused = useStackUpdateRefusal(stackId, services);
  if (!refused.length) return <StackUpdatePanel services={services} actions={actions} {...props} />;
  return <StackUpdatePanel services={services} actions={{ ...actions, updateLabel: t("actionReviewUpdates") }} {...props} notice={<StackUpdateRefusal bindings={refused} services={services} />} />;
}

export function StackUpdateIndicator({
  name,
  services,
  actions,
  side,
  times,
  gaps,
  projectPending,
  quietUnchecked,
  stackId,
}: {
  /** Names what refuses the pending updates; read only while the card is open. */
  stackId?: string;
  name: string;
  services: Pick<Service, "name" | "update">[];
  actions?: UpdateActions;
  side?: "top" | "bottom" | "left" | "right";
  times?: UpdateTimes;
  gaps?: UpdateGaps;
  projectPending?: number;
  quietUnchecked?: boolean;
}) {
  const t = useTranslations("common.updates");
  const s = withProjectPending(summarizeUpdates(services), projectPending);
  const driftText = useTranslations("stacks.imageDrift");
  const updateState = useStackUpdateLabel()(s);
  const drifted = services.some(service => service.update.runningImageRefs?.length);
  const state = !drifted ? updateState : !s.pending && ["unchecked", "current"].includes(s.visual) ? driftText("title") : `${updateState}, ${driftText("title")}`;
  return (
    <InteractiveHoverCard label={t("triggerLabel", { name, state })} side={side} contentClassName="w-96 max-w-[calc(100vw-1rem)]" content={stackId ? <RefusalAwarePanel stackId={stackId} services={services} actions={actions} times={times} gaps={gaps} /> : <StackUpdatePanel services={services} actions={actions} times={times} gaps={gaps} />}>
      {quietUnchecked && !drifted && !s.pending && (s.visual === "unknown" || s.visual === "unchecked") && !services.some(({ update }) => update.state === "local")
        ? <span aria-hidden className="px-1 text-muted-foreground">–</span>
        : <StackUpdateChip services={services} projectPending={projectPending} />}
    </InteractiveHoverCard>
  );
}
