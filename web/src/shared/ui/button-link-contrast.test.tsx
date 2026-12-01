// Source: docklet-next/issues/741
// Revision: 415aab944aab16ebb25aac1abc6572c2c181720c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original regression for the link variant's text colour.

import { render } from "@testing-library/react";
import { expect, it } from "vitest";
import { DEFAULT_PALETTE, paletteTokens } from "@/shared/theme/palette";
import { Button } from "./button";

// #741: the raw primary fill misses 4.5:1 for small text in the dark scheme.
// Link buttons use --primary-text, which the palette derives to >= 4.5:1
// against background, card (and popover) surfaces for every chosen colour.
it("link buttons use the contrast-derived primary text token, never the raw primary", () => {
  const { getByRole } = render(<Button variant="link">Details</Button>);
  const classes = getByRole("button", { name: "Details" }).className.split(/\s+/);
  expect(classes.includes("text-primary-text")).toBe(true);
  expect(classes.includes("text-primary")).toBe(false);
  for (const theme of ["light", "dark"] as const) {
    expect(paletteTokens(DEFAULT_PALETTE, theme).report.primaryText >= 4.5).toBe(true);
  }
});
