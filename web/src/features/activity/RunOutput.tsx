import type { AppLocale } from "@/domain/locale";
import { ChevronRight, Download, Terminal } from "lucide-react";
import { useEffect, useMemo, useRef } from "react";
import { useLocale, useTimeZone, useTranslations } from "use-intl";

import type { ActionRun } from "@/domain/model";
import { useAdapter } from "@/data/use-adapter";
import { CopyButton } from "@/shared/components/code-block";
import { ToneBadge } from "@/shared/components/tone";
import { downloadBlob } from "@/shared/lib/tar";
import { cn } from "@/shared/lib/utils";
import { Button } from "@/shared/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/shared/ui/collapsible";

import { collapseOutput, type OutputRow } from "./output-collapse";
import { outputFallback, useOutputView } from "./output-view-store";
import { outputText, outputTime } from "./run-output-text";

function LineView({ row, timeZone }: { row: OutputRow; timeZone: string }) {
  const t = useTranslations("activity.output");
  const { line, frames } = row;
  return (
    <li
      data-stream={line.stream}
      data-level={line.level}
      data-frames={frames > 1 ? frames : undefined}
      title={[outputTime(line.at, timeZone), frames > 1 ? t("folded", { count: frames }) : undefined].filter(Boolean).join(" · ")}
      className={cn(
        "grid grid-cols-[max-content] sm:grid-cols-[5rem_max-content] gap-x-2 border-l-2 border-transparent px-2 py-px",
        line.stream === "cmd" && "mt-1 text-primary-text",
        line.stream === "stderr" && "text-foreground/75",
        line.stream === "note" && "text-muted-foreground italic",
        line.level === "error" && "border-destructive bg-destructive/8 text-destructive",
        line.level === "warn" && "border-warning bg-warning/8 text-warning",
      )}
    >
      <time dateTime={line.at} className="hidden text-muted-foreground tabular-nums sm:block">
        {outputTime(line.at, timeZone).slice(0, 8)}
      </time>
      <span className="whitespace-pre">{line.stream === "cmd" ? `$ ${line.text.replace(/^ /, "")}` : line.text.replace(/^ /, "")}</span>
    </li>
  );
}

/**
 * Expandable raw Docker/Compose output of one action: chronological stdout
 * and stderr with timestamps, layer progress folded into one updating line,
 * live while the action runs, error diagnosis highlighted, copy and download.
 * View state belongs to the run, so every run keeps its own.
 */
/**
 * `collapseKnownFailure`: the status-block surfaces (focus design, Deployments, action center) apply K-1; timeline and console keep failed output open.
 * `serviceFailureShown`: the surface renders the run's named service failures (RunHealthFailures), which count as a specific reason.
 */
export function RunOutput({ run, defaultOpen = false, fill = false, className, errorCode, collapseKnownFailure = false, serviceFailureShown = false }: { run: ActionRun; defaultOpen?: boolean; fill?: boolean; className?: string; errorCode?: string; collapseKnownFailure?: boolean; serviceFailureShown?: boolean }) {
  const t = useTranslations("activity.output");
  // The app's IntlProvider carries the effective hub zone, never the browser zone.
  const timeZone = useTimeZone() ?? "UTC";
  const adapter = useAdapter();
  const locale = useLocale() as AppLocale;
  const [view, setView, chosen] = useOutputView(run.id, outputFallback(run, defaultOpen, locale, errorCode, collapseKnownFailure, serviceFailureShown));
  const listRef = useRef<HTMLOListElement>(null);
  const stick = useRef(true);
  // Folded rows keep their index, so it serves as a stable key.
  const rows = useMemo(() => collapseOutput(run.output, locale).map((row, index) => ({ ...row, index })), [run.output, locale]);
  const shown = view.onlyStderr ? rows.filter((r) => r.line.stream === "stderr") : rows;
  const errors = run.output.filter((l) => l.level === "error").length;
  const last = shown.at(-1);

  // Follows new and updated lines while the action runs, unless the reader scrolled up.
  useEffect(() => {
    const el = listRef.current;
    if (el && view.open && stick.current) el.scrollTop = el.scrollHeight;
  }, [view.open, shown.length, last?.line]);

  if (run.status !== "running" && run.status !== "queued" && run.output.length === 0 && !run.outputTruncated) return null;

  return (
    <Collapsible
      open={view.open}
      onOpenChange={(open) => setView({ open })}
      // Inline-size containment keeps unwrapped lines from widening grid or flex ancestors.
      className={cn("min-w-0 max-w-full overflow-hidden rounded-xl border bg-background/40 [contain:inline-size]", fill && (view.open ? "flex min-h-64 flex-col" : "shrink-0"), className)}
      data-slot="run-output"
      data-run={run.id}
      // Output that opens by itself on a failure must not resize the dialog.
      data-expanded={view.open && (chosen || defaultOpen) ? true : undefined}
    >
      <div className="flex flex-wrap items-center gap-2 px-3 py-2">
        <CollapsibleTrigger className="group/out flex min-w-0 items-center gap-1.5 rounded-md text-xs font-medium outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring" aria-label={view.open ? t("hide") : t("show")}>
          <ChevronRight className="size-3.5 transition-transform duration-(--dur-fast) group-data-[state=open]/out:rotate-90" aria-hidden />
          <Terminal className="size-3.5 text-muted-foreground" aria-hidden />
          {t("title")}
        </CollapsibleTrigger>
        {adapter.kind === "demo" && (
          <ToneBadge tone="violet" className="h-5 px-1.5 text-[10.5px]" title={`${t("hint")} ${t("stderrNote")} ${t("foldNote")}`}>
            {t("simulated")}
          </ToneBadge>
        )}
        <span className="text-[11px] text-muted-foreground tabular-nums">{t("lines", { count: rows.length })}</span>
        {errors > 0 && (
          <ToneBadge tone="err" className="h-5 px-1.5 text-[10.5px]">
            {t("errors", { count: errors })}
          </ToneBadge>
        )}
        {run.status === "running" && <span className="text-[11px] text-primary-text max-sm:sr-only">{t("live")}</span>}
        {view.open && (
          <span className="ml-auto flex flex-wrap items-center gap-1.5">
            <Button type="button" size="sm" variant="ghost" className="h-7 text-xs" aria-pressed={view.onlyStderr} onClick={() => setView({ onlyStderr: !view.onlyStderr })}>
              {t("onlyErrors")}
            </Button>
            <CopyButton text={outputText(run, locale)} label={t("copy")} className="h-7 text-xs" />
            <Button type="button" size="sm" variant="outline" className="h-7 text-xs" onClick={() => downloadBlob(`${run.id}.log`, outputText(run, locale), "text/plain")}>
              <Download data-icon="inline-start" />
              {t("download")}
            </Button>
          </span>
        )}
      </div>
      <CollapsibleContent className={cn("min-w-0 max-w-full", fill && "flex min-h-0 flex-1 flex-col")}>
        {run.outputTruncated && <p role="note" className="px-3 pb-1.5 text-xs text-warning">{t("truncated")}</p>}
        {/* Filling a phone dialog, the hint stays on the badge's tooltip so the lines get the height. */}
        <p className={cn("px-3 pb-1.5 text-[11px] text-muted-foreground", fill && "max-sm:hidden")}>
          {t("hint")} {t("stderrNote")} {t("foldNote")}
        </p>
        {shown.length ? (
          <ol
            ref={listRef}
            tabIndex={0}
            aria-label={t("title")}
            onScroll={(e) => {
              const el = e.currentTarget;
              stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
            }}
            className={cn("grid auto-rows-min grid-cols-[minmax(max-content,1fr)] min-w-0 max-w-full overflow-auto border-t bg-code py-1.5 font-mono text-[11.5px] leading-relaxed outline-none focus-visible:ring-2 focus-visible:ring-ring", fill ? "min-h-0 flex-1" : "max-h-80")}
          >
            {shown.map((r) => (
              <LineView key={r.index} row={r} timeZone={timeZone} />
            ))}
          </ol>
        ) : (
          <p className="border-t px-3 py-2 text-xs text-muted-foreground">{t("empty")}</p>
        )}
      </CollapsibleContent>
    </Collapsible>
  );
}
