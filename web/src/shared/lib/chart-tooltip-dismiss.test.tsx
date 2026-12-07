// Source: docklet-next/web/src/features/security/OverviewCharts.tsx
// Revision: a2c76d8f0b3b6cea458c360ab9c5cc46827b44ad
// Retrieved: 2026-12-07
// License: Apache-2.0
// Deviations: Original regression test for touch chart tooltip dismissal.

import { act, fireEvent, render, screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { useChartTooltipDismiss } from "./chart-tooltip-dismiss";

function Probe() {
  const { ref, active } = useChartTooltipDismiss();
  return <><div ref={ref} data-testid="chart">{String(active)}</div><button type="button">outside</button></>;
}

const down = (target: Element, pointerType: string) => act(() => { fireEvent.pointerDown(target, { pointerType }); });

it("hides a touch-opened chart tooltip after an outside touch and restores it on the next press inside", () => {
  render(<Probe />);
  const chart = screen.getByTestId("chart");
  expect(chart.textContent).toBe("undefined");
  down(screen.getByRole("button", { name: "outside" }), "touch");
  expect(chart.textContent).toBe("false");
  down(chart, "touch");
  expect(chart.textContent).toBe("undefined");
});

it("keeps mouse hover tooltips after an outside mouse click", () => {
  render(<Probe />);
  const chart = screen.getByTestId("chart");
  down(screen.getByRole("button", { name: "outside" }), "mouse");
  expect(chart.textContent).toBe("undefined");
});

it("restores the tooltip when the mouse or keyboard returns to the chart after a touch dismissal", () => {
  render(<Probe />);
  const chart = screen.getByTestId("chart");
  down(screen.getByRole("button", { name: "outside" }), "touch");
  act(() => { fireEvent.pointerMove(chart, { pointerType: "mouse" }); });
  expect(chart.textContent).toBe("undefined");
  down(screen.getByRole("button", { name: "outside" }), "touch");
  act(() => { fireEvent.focusIn(chart); });
  expect(chart.textContent).toBe("undefined");
});
