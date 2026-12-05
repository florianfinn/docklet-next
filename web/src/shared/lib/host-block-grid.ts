import type { CSSProperties } from "react";

/**
 * Host blocks as balanced CSS columns of at least `--hb-min`: at most `max`
 * columns and never more than there are blocks, so blocks pack without gaps
 * below short ones and every column has the same width. With `maxWidth` the
 * container is no wider than `count` blocks of it, so one or two hosts keep a
 * bounded width instead of filling the row. The column gap is 1rem.
 */
export function blockColumns(count: number, max?: number, maxWidth?: string): CSSProperties {
  const n = Math.max(1, Math.min(max ?? count, count));
  return {
    columns: `var(--hb-min) ${n}`,
    columnGap: "1rem",
    maxWidth: max && maxWidth ? `calc(${n} * ${maxWidth} + ${n - 1}rem)` : undefined,
  };
}
