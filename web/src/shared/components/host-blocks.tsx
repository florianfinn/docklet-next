import { ArrowDownAZ, ArrowUpZA } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";

import { hostTone } from "@/domain/hosts";
import type { Host } from "@/domain/model";
import { useFitView } from "@/shared/hooks/use-fit-view";
import type { FitView } from "@/shared/lib/fit-view";
import type { SortDir, SortState } from "@/shared/lib/table-sort";
import { blockMaxWidth, columnCount, packBlocks } from "@/shared/lib/host-block-grid";
import { Button } from "@/shared/ui/button";

import { CardSortBar, OverviewView, type OverviewColumn, type TableView } from "./overview/overview-table";
import { ToneBadge, ToneDot } from "./tone";

export interface HostBlockLabels {
  region: string;
  order: string;
  asc: string;
  desc: string;
  empty: string;
  status: (h: Host) => string;
}

interface HostBlocksProps<T, K extends string> {
  /** Visible hosts in name order; the block order follows hostDir. */
  hosts: Host[];
  /** Filtered and sorted rows; each block keeps their relative order. */
  rows: T[];
  hostOf: (row: T) => string;
  hostDir: SortDir;
  onHostDir: (dir: SortDir) => void;
  labels: HostBlockLabels;
  summary: (host: Host, rows: T[]) => ReactNode;
  actions?: (host: Host) => ReactNode;
  /** Hide blocks without rows, e.g. while a search or status filter is active. */
  hideEmpty?: boolean;
  /**
   * Narrowest column of the block grid for the current mode, e.g. "34rem".
   * All blocks share one column width; a table that does not fit it switches
   * to its condensed table and then to cards.
   */
  minWidth: string;
  /**
   * Optional density limits: at most this many blocks per row even on 21:9
   * screens, and no block wider than `maxBlockWidth`, so one host or a filter
   * never stretches a block over the whole page. Without them the grid fills
   * the row as before.
   */
  maxColumns?: number;
  maxBlockWidth?: string;
  /** Mode and similar inputs; a change measures every block again. */
  fitKey: string;
  /** Shared widths in rem for tables in this group; the name column fills the remainder. */
  columnWidths?: Readonly<Record<string, number>>;
  columns: (view: TableView) => OverviewColumn<K>[];
  sort: SortState<K>;
  onSort: (key: K) => void;
  sortLabel: (column: string) => string;
  sortExtra?: ReactNode;
  /**
   * Where card-view blocks offer sorting: one shared bar above the blocks
   * ("top"), or a compact control in each card block's header ("header"),
   * for pages whose table blocks already sort through column headers.
   */
  sortBar?: "top" | "header";
  selecting: boolean;
  selectFor: (host: Host, rows: T[]) => ReactNode;
  actionsLabel: string;
  dense: boolean;
  /** Rows hidden from the overview; shown collapsed at the bottom of their host's block. */
  hidden?: T[];
  renderHidden?: (host: Host, rows: T[]) => ReactNode;
  /** Live load sort: rows reorder every tick and must not animate. */
  liveSort?: boolean;
  children: (host: Host, rows: T[], view: FitView, columns: OverviewColumn<K>[]) => ReactNode;
}

/**
 * Host blocks in masonry columns without horizontal scrolling (see
 * useMasonry). Every column has the same width at a given screen; the number
 * of columns follows the available width and the mode's minimum. A short
 * block leaves no gap below it. Each block measures its own table and falls back to the
 * condensed table or cards when its column is too narrow. Filters, sort and
 * selection are the page's own.
 */
export function HostBlocks<T, K extends string>(props: HostBlocksProps<T, K>) {
  const { hosts, rows, hostOf, hostDir, onHostDir, labels, hideEmpty, minWidth, hidden = [] } = props;
  const [cardBlocks, setCardBlocks] = useState<Record<string, boolean>>({});
  const ordered = hostDir === "asc" ? hosts : hosts.toReversed();
  const blocks = ordered
    .map((h) => ({ host: h, rows: rows.filter((r) => hostOf(r) === h.id), hidden: hidden.filter((r) => hostOf(r) === h.id) }))
    .filter((b) => !hideEmpty || b.rows.length || b.hidden.length);
  const anyCards = (props.sortBar ?? "top") === "top" && blocks.some((b) => cardBlocks[b.host.id]);
  const grid = useRef<HTMLDivElement>(null);
  const probe = useRef<HTMLDivElement>(null);
  const remProbe = useRef<HTMLDivElement>(null);
  const cap = blockMaxWidth(blocks.length, props.maxColumns, props.maxBlockWidth);
  useMasonry(grid, probe, remProbe, minWidth, props.maxColumns, blocks.map((b) => b.host.id).join());
  return (
    <div className="relative flex flex-col gap-2" data-slot="host-blocks" data-live-sort={props.liveSort || undefined}>
      {/* Layout probes for useMasonry, outside the flex flow: one as wide as the grid (same width cap) and one gap (gap-4) high, one 1rem high for rem-based minimum widths. */}
      <div ref={probe} aria-hidden data-slot="host-block-probe" className="pointer-events-none invisible absolute inset-x-0 top-0 h-4" style={{ maxWidth: cap }} />
      <div ref={remProbe} aria-hidden data-slot="host-block-probe-rem" className="pointer-events-none invisible absolute top-0 left-0 h-[1rem] w-px" />
      <div className="flex flex-wrap items-center justify-end gap-2">
        {anyCards && <CardSortBar columns={props.columns("table")} sort={props.sort} onSort={props.onSort} extra={props.sortExtra} />}
        <span className="flex-1" />
        <Button variant="ghost" size="sm" className="h-7 text-xs text-muted-foreground" onClick={() => onHostDir(hostDir === "asc" ? "desc" : "asc")} aria-label={`${labels.order}: ${hostDir === "asc" ? labels.asc : labels.desc}`}>
          {hostDir === "asc" ? <ArrowDownAZ data-icon="inline-start" /> : <ArrowUpZA data-icon="inline-start" />}
          {labels.order}: {hostDir === "asc" ? labels.asc : labels.desc}
        </Button>
      </div>
      <div
        ref={grid}
        role="region"
        aria-label={labels.region}
        data-slot="host-block-grid"
        data-max-columns={props.maxColumns}
        className="relative flex w-full flex-col gap-4"
        style={{ maxWidth: cap }}
      >
        {blocks.map(({ host, rows: own, hidden: ownHidden }) => (
          <HostBlock key={host.id} {...props} host={host} rows={own} hiddenRows={ownHidden} onCards={(on) => setCardBlocks((s) => (!!s[host.id] === on ? s : { ...s, [host.id]: on }))} />
        ))}
      </div>
    </div>
  );
}

function HostBlock<T, K extends string>({ host, rows, hiddenRows, onCards, ...p }: HostBlocksProps<T, K> & { host: Host; rows: T[]; hiddenRows: T[]; onCards: (on: boolean) => void }) {
  const { view, ref } = useFitView<HTMLElement>(`${p.fitKey}|${rows.length}`);
  useEffect(() => onCards(view === "cards"), [view, onCards]);
  const columns = p.columns(view === "cards" ? "table" : view);
  return (
    <section
      data-host-block={host.id}
      data-view={view}
      data-glow
      aria-labelledby={`hb-${host.id}`}
      style={{ "--host": host.color } as React.CSSProperties}
      className="min-w-0 overflow-clip rounded-2xl border border-(--host)/35 bg-card/60"
    >
      <header className="flex flex-wrap items-center gap-x-2.5 gap-y-1 border-b border-(--host)/30 bg-(--host)/10 px-3.5 py-2.5">
        <span className="size-2.5 shrink-0 rounded-[3px] bg-(--host)" aria-hidden />
        <h3 id={`hb-${host.id}`} className="font-semibold tracking-tight">
          {host.name}
        </h3>
        {host.status !== "online" && (
          <ToneBadge tone={hostTone(host)} className="h-5 px-1.5 text-[10.5px]">
            <ToneDot tone={hostTone(host)} pulse className="size-1.5" />
            {p.labels.status(host)}
          </ToneBadge>
        )}
        <span className="ml-auto text-xs text-muted-foreground tabular-nums">{p.summary(host, rows)}</span>
        {p.actions && <div className="flex max-w-full flex-wrap items-center gap-2" data-slot="host-block-actions">{p.actions(host)}</div>}
        {p.sortBar === "header" && view === "cards" && (
          <div className="flex w-full justify-end" data-slot="host-block-sort">
            <CardSortBar compact label={host.name} columns={p.columns("table")} sort={p.sort} onSort={p.onSort} extra={p.sortExtra} />
          </div>
        )}
      </header>
      {rows.length ? (
        <div className="min-w-0 px-1.5 py-1">
          <OverviewView
            view={view}
            columns={columns}
            columnWidths={p.columnWidths}
            sort={p.sort}
            onSort={p.onSort}
            sortLabel={p.sortLabel}
            selecting={p.selecting}
            select={p.selectFor(host, rows)}
            actionsLabel={p.actionsLabel}
            dense={p.dense}
            sortBar={false}
            listLabel={host.name}
            innerRef={ref}
          >
            {p.children(host, rows, view, columns)}
          </OverviewView>
        </div>
      ) : (
        <p className="px-3.5 py-4 text-xs text-muted-foreground">{p.labels.empty}</p>
      )}
      {hiddenRows.length > 0 && p.renderHidden && <div className="pb-1.5">{p.renderHidden(host, hiddenRows)}</div>}
    </section>
  );
}

/**
 * Masonry layout: every block gets the same column width, is measured and is
 * placed absolutely by packBlocks. A block's height depends only on that
 * width, never on its column, so placement cannot feed back into heights; no
 * grid tracks are involved. Without a measurable width or height (first
 * paint, tests) the blocks stay a plain vertical stack.
 *
 * Layout changes are applied before paint: in the ResizeObserver callback,
 * or in a MutationObserver microtask for root style changes, so a growing
 * block never overlaps a neighbour or the content below the grid. Only a
 * block-only notification that would need a block resize (a new column width,
 * or the plain-stack fallback for a zero-width grid or a block without height)
 * falls back to the next frame, after an immediate repack at the current
 * widths.
 * A ResizeObserver callback may not resize an observed element at or above the delivered
 * depth, so the grid itself is not observed. Two probes one level above the
 * blocks carry the inputs of the column width: one has the grid's width
 * (available width and width cap) and the gap as its height (density, root
 * font size), the other is 1rem high for a rem-based minimum width. Probes
 * see changes at layout resolution; a root font or gap change below it is
 * caught by a MutationObserver on the root's inline style. Block count, mode
 * and the minimum width string re-run this effect. Block widths change only
 * when a probe was delivered or the root metrics changed; block-only
 * notifications (content growth) leave the width unchanged and move blocks
 * and the grid height.
 */
function useMasonry(gridRef: React.RefObject<HTMLDivElement | null>, probeRef: React.RefObject<HTMLDivElement | null>, remProbeRef: React.RefObject<HTMLDivElement | null>, minWidth: string, max: number | undefined, blockKey: string) {
  useLayoutEffect(() => {
    const grid = gridRef.current, probe = probeRef.current, remProbe = remProbeRef.current;
    if (!grid) return;
    const items = [...grid.children] as HTMLElement[];
    let frame = 0;
    const reset = () => {
      grid.style.height = "";
      for (const el of items) el.style.position = el.style.width = el.style.left = el.style.top = "";
    };
    // Repacks at the blocks' current widths and column offsets, resizing no block. The plain stack is in flow and cannot overlap.
    const repack = (gap: number) => {
      if (items.some((el) => el.style.position !== "absolute")) return;
      const lefts = [...new Set(items.map((el) => el.style.left))].sort((x, y) => parseFloat(x) - parseFloat(y));
      const { places, height } = packBlocks(items.map((el) => el.getBoundingClientRect().height), lefts.length, gap);
      places.forEach(({ column: c, top }, i) => Object.assign(items[i]!.style, { left: lefts[c], top: `${top}px` }));
      grid.style.height = `${height}px`;
    };
    /**
     * Lays the blocks out. With `resizeBlocks` false no block changes size; a
     * layout that would need it (a column width change the probes missed, or
     * the plain-stack fallback) repacks at the current widths now and follows
     * in the next frame.
     */
    const place = (resizeBlocks: boolean) => {
      // Fractional width: clientWidth rounds, which could widen a capped column by a fraction of a pixel.
      const width = grid.getBoundingClientRect().width;
      const rem = parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
      // The computed gap-4 follows density and root font size like the width cap (blockMaxWidth).
      const gap = parseFloat(getComputedStyle(grid).rowGap) || rem;
      const defer = () => {
        repack(gap);
        cancelAnimationFrame(frame);
        frame = requestAnimationFrame(() => place(true));
      };
      if (!width || !items.length) return resizeBlocks ? reset() : defer();
      const n = columnCount(width, parseFloat(minWidth) * (minWidth.endsWith("rem") ? rem : 1), items.length, max, gap);
      const column = (width - (n - 1) * gap) / n;
      // Style serialisation rounds px values, so the current width counts as unchanged within 0.01 px and is not rewritten.
      const kept = items.every((el) => el.style.position === "absolute" && Math.abs(parseFloat(el.style.width) - column) < 0.01);
      if (!resizeBlocks && !kept) return defer();
      if (!kept) for (const el of items) Object.assign(el.style, { position: "absolute", width: `${column}px` });
      const heights = items.map((el) => el.getBoundingClientRect().height);
      if (heights.some((h) => h <= 0)) return resizeBlocks ? reset() : defer();
      const { places, height } = packBlocks(heights, n, gap);
      places.forEach(({ column: c, top }, i) => Object.assign(items[i]!.style, { left: `${c * (column + gap)}px`, top: `${top}px` }));
      grid.style.height = `${height}px`;
    };
    place(true);
    if (typeof ResizeObserver === "undefined" || !probe || !remProbe) return reset;
    const ro = new ResizeObserver((entries) => place(entries.some((e) => e.target === probe || e.target === remProbe)));
    ro.observe(probe);
    ro.observe(remProbe);
    for (const el of items) ro.observe(el, { box: "border-box" });
    // Appearance settings write the root's inline style (font scale, spacing). A sub-pixel root font change can
    // move the column count without resizing any observed element, so a changed root font size or gap re-runs
    // the layout in this microtask, before paint and outside the ResizeObserver callback.
    const metrics = () => `${getComputedStyle(document.documentElement).fontSize}|${getComputedStyle(grid).rowGap}`;
    let seen = metrics();
    const mo = new MutationObserver(() => {
      const next = metrics();
      if (next === seen) return;
      seen = next;
      place(true);
    });
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["style"] });
    return () => {
      cancelAnimationFrame(frame);
      mo.disconnect();
      ro.disconnect();
      reset();
    };
  }, [gridRef, probeRef, remProbeRef, minWidth, max, blockKey]);
}
