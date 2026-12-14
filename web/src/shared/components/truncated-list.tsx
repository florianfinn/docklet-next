// Source: docklet-next/issues/864
// Revision: 126684e475e356d474a2e0e6f67c97babc0a3ea7
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 calm UI primitive.

import type { ReactNode } from "react";
import { useTranslations } from "use-intl";

import { cn } from "@/shared/lib/utils";
import { Popover, PopoverContent, PopoverTrigger } from "@/shared/ui/popover";

export interface TruncatedItem {
  key: string;
  /** Plain text for the "+N" button's accessible name and the full list. */
  text: string;
  node?: ReactNode;
}

/**
 * Two entries plus a "+N" button (calm-ui.md, rule 5). The button opens a popover
 * with every entry; three entries show in full because "+1" saves nothing.
 */
export function TruncatedList({ items, max = 2, className, itemClassName }: { items: TruncatedItem[]; max?: number; className?: string; itemClassName?: string }) {
  const t = useTranslations("common.truncated");
  const cut = items.length > max + 1;
  const shown = cut ? items.slice(0, max) : items;
  const rest = cut ? items.slice(max) : [];
  return (
    <span data-slot="truncated-list" className={cn("inline-flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5", className)}>
      {shown.map((item) => (
        <span key={item.key} data-slot="truncated-item" className={cn("min-w-0 break-words", itemClassName)}>
          {item.node ?? item.text}
        </span>
      ))}
      {cut && (
        <Popover>
          <PopoverTrigger asChild>
            <button
              type="button"
              data-slot="truncated-more"
              data-row-stop
              aria-label={t("moreLabel", { count: rest.length, items: rest.map((item) => item.text).join(", ") })}
              onClick={(e) => e.stopPropagation()}
              className="rounded-full bg-muted px-1.5 text-xs font-medium text-muted-foreground tabular-nums outline-none hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50"
            >
              {t("more", { count: rest.length })}
            </button>
          </PopoverTrigger>
          <PopoverContent align="start" aria-label={t("all", { count: items.length })} className="w-auto max-w-[min(20rem,calc(100vw-1rem))] p-2 text-sm" onClick={(e) => e.stopPropagation()}>
            {/* Bounded by the space Radix reports; the focused list scrolls by keyboard, wheel and touch. */}
            <ul data-slot="truncated-all" tabIndex={0} aria-label={t("all", { count: items.length })} className="flex max-h-[min(20rem,calc(var(--radix-popover-content-available-height)-1rem))] flex-col gap-0.5 overflow-y-auto overscroll-contain rounded-sm outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
              {items.map((item) => (
                <li key={item.key} className="break-words">{item.node ?? item.text}</li>
              ))}
            </ul>
          </PopoverContent>
        </Popover>
      )}
    </span>
  );
}
