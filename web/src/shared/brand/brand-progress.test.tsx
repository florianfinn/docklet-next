// Source: docklet-next/issues/580
// Revision: 0564141e448f582b173733d72d7abd7007725c0d
// Retrieved: 2026-12-20
// License: Apache-2.0
// Deviations: Original cross-fade proofs for the loader-to-logo hand-over.

import { act, render } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { BrandProgress, SETTLE_FADE_MS } from "./BrandProgress";

beforeEach(() => { vi.useFakeTimers(); (Element.prototype as unknown as { animate: unknown }).animate = vi.fn(() => ({ cancel: vi.fn(), finished: Promise.resolve() })); });
afterEach(() => { vi.useRealTimers(); delete (Element.prototype as unknown as { animate?: unknown }).animate; });

const state = (root: HTMLElement) => {
  const [first, second] = [...root.querySelector('[data-slot="brand-progress"]')!.children] as HTMLElement[];
  const loader = first?.querySelector('[data-slot="brand-loader"]') ? first : undefined, logo = second ?? first!;
  return { loader: loader ? !loader.className.includes("opacity-0") : undefined, logo: !logo.className.includes("opacity-0") };
};

it("fades the loader out and the logo in when the wait ends, then stops the loader", () => {
  const view = render(<BrandProgress done={false} />);
  expect(state(view.container)).toEqual({ loader: true, logo: false });
  view.rerender(<BrandProgress done />);
  // Both layers stay mounted during the fade: no hard cut.
  expect(state(view.container)).toEqual({ loader: false, logo: true });
  act(() => { vi.advanceTimersByTime(SETTLE_FADE_MS); });
  expect(state(view.container)).toEqual({ loader: undefined, logo: true });
});

it("starts settled without a loader when already done", () => {
  const view = render(<BrandProgress done />);
  expect(state(view.container)).toEqual({ loader: undefined, logo: true });
});
