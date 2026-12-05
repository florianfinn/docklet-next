/**
 * Default gap between host blocks in px. The grid's gap is gap-4, which follows
 * the density's --spacing and the root font size; the grid passes its computed gap.
 */
export const BLOCK_GAP = 16;

/**
 * Density bound: with a cap the container is no wider than `count` blocks of
 * `maxWidth`, so one or two hosts keep a bounded width instead of filling the row.
 * The gaps use the grid's gap-4 length, so a capped column is exactly `maxWidth`.
 */
export function blockMaxWidth(count: number, max?: number, maxWidth?: string): string | undefined {
  const n = Math.max(1, Math.min(max ?? count, count));
  return max && maxWidth ? `calc(${n} * ${maxWidth} + ${n - 1} * 4 * var(--spacing, 0.25rem))` : undefined;
}

/** Columns of at least `min` px that fit `width` (one full-width column when narrower), at most `max` and never more than there are blocks. */
export function columnCount(width: number, min: number, count: number, max?: number, gap = BLOCK_GAP): number {
  return Math.max(1, Math.min(Math.floor((width + gap) / (min + gap)), max ?? count, count));
}

/**
 * Masonry placement: each block, in host order, goes below the currently
 * shortest column (the leftmost on ties). All columns share one width, so a
 * block's height never depends on where it is placed.
 */
export function packBlocks(heights: number[], columns: number, gap = BLOCK_GAP): { places: { column: number; top: number }[]; height: number } {
  const bottoms = Array<number>(Math.max(1, columns)).fill(0);
  const places = heights.map((h) => {
    const column = bottoms.indexOf(Math.min(...bottoms));
    const top = bottoms[column]!;
    bottoms[column] = top + h + gap;
    return { column, top };
  });
  return { places, height: Math.max(0, Math.max(...bottoms) - gap) };
}
