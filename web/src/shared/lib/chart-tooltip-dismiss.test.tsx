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

it("hides a touch-opened chart tooltip after a press outside and restores it on the next press inside", () => {
  render(<Probe />);
  const chart = screen.getByTestId("chart");
  expect(chart.textContent).toBe("undefined");
  act(() => { fireEvent.pointerDown(screen.getByRole("button", { name: "outside" })); });
  expect(chart.textContent).toBe("false");
  act(() => { fireEvent.pointerDown(chart); });
  expect(chart.textContent).toBe("undefined");
});
