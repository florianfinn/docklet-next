// Source: docklet-next/issues/864
// Revision: 126684e475e356d474a2e0e6f67c97babc0a3ea7
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 calm UI primitive.

import { Info } from "lucide-react";
import { useRef, type ReactNode } from "react";
import { useTranslations } from "use-intl";

import { HELP_OPEN_DELAY } from "@/shared/help/help-tooltip";
import { useHelpOpen } from "@/shared/help/use-help-open";
import { cn } from "@/shared/lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/shared/ui/tooltip";

type Side = "top" | "right" | "bottom" | "left";

/**
 * "?" button for text that used to stand on screen (calm-ui.md, rule 2). Unlike
 * HelpTooltip it always renders, also with explanations off. Hover and keyboard
 * focus open it, a click or tap toggles it, Escape closes it.
 */
export function InfoHint({ title, children, side = "top", className }: { title: string; children: ReactNode; side?: Side; className?: string }) {
  const t = useTranslations("common.info");
  const { open, request, setOpen, trigger } = useHelpOpen();
  const openBefore = useRef(false);
  return (
    <Tooltip open={open} onOpenChange={request} delayDuration={HELP_OPEN_DELAY}>
      <TooltipTrigger asChild ref={trigger}>
        <button
          type="button"
          data-slot="info-hint"
          data-row-stop
          aria-label={t("trigger", { title })}
          onPointerDown={() => {
            openBefore.current = open;
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter" || e.key === " ") openBefore.current = open;
          }}
          onClick={(e) => {
            e.preventDefault();
            e.stopPropagation();
            setOpen(!openBefore.current);
          }}
          className={cn(
            "inline-grid size-5 shrink-0 place-items-center rounded-full align-middle text-muted-foreground transition-colors outline-none hover:text-control-text focus-visible:text-control-text focus-visible:ring-[3px] focus-visible:ring-ring/50 [&_svg]:size-3.5",
            className,
          )}
        >
          <Info aria-hidden />
        </button>
      </TooltipTrigger>
      <TooltipContent side={side} sideOffset={6} collisionPadding={8} data-info-content="" className="max-w-[min(20rem,calc(100vw-1rem))] text-left leading-relaxed">
        {children}
      </TooltipContent>
    </Tooltip>
  );
}
