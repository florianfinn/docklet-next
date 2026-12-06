// Source: docklet-next/issues/792
// Revision: 48d4be30f2155c912882c8038bee12ec3bda3591
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original installability guard over the public manifest, icons and index.html.

import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

const manifest = JSON.parse(readFileSync("public/app.webmanifest", "utf8")) as {
  name: string; short_name: string; start_url: string; scope: string; display: string; icons: { src: string; sizes: string; type: string; purpose: string }[];
};

/** Width and height from the PNG IHDR chunk. */
function pngSize(file: string): string {
  const bytes = readFileSync(file);
  return `${bytes.readUInt32BE(16)}x${bytes.readUInt32BE(20)}`;
}

describe("web app manifest", () => {
  it("installs at the domain root as a standalone app", () => {
    expect([manifest.name, manifest.short_name, manifest.start_url, manifest.scope, manifest.display]).toEqual(["Docklet Next", "Docklet", "/", "/", "standalone"]);
  });

  it("lists 192 and 512 px icons and a maskable icon whose files match their sizes", () => {
    const listed = manifest.icons.map((i) => `${i.sizes}/${i.purpose}`);
    expect(listed).toEqual(["192x192/any", "512x512/any", "512x512/maskable"]);
    for (const icon of manifest.icons) expect([icon.type, pngSize(`public${icon.src}`)]).toEqual(["image/png", icon.sizes]);
    expect(pngSize("public/apple-touch-icon.png")).toBe("180x180");
  });

  it("is linked from index.html with apple-touch-icon and scheme theme colours", () => {
    const html = readFileSync("index.html", "utf8");
    expect([
      html.includes('<link rel="manifest" href="/app.webmanifest" />'),
      html.includes('<link rel="apple-touch-icon" href="/apple-touch-icon.png" />'),
      /<meta name="theme-color" media="\(prefers-color-scheme: dark\)"/.test(html),
      /<meta name="theme-color" media="\(prefers-color-scheme: light\)"/.test(html),
    ]).toEqual([true, true, true, true]);
  });
});
