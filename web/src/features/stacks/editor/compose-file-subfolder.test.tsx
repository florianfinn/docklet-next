// Source: docklet-next/issues/833
// Revision: f295fb4032f8521466d00f59cd9523842fccc28b
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original editor tree test for a subfolder Compose base.

import { screen } from "@testing-library/react";
import { expect, it } from "vitest";
import type { Stack } from "@/domain/model";
import { useStackDefinitionHint } from "@/shared/hooks/use-stack-definition-hint";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { renderWithApp } from "@/test/render";
import { ComposeFileTree } from "./ComposeFileTree";

it("names the selected subfolder Compose base in the file tree", () => {
  renderWithApp(<ComposeFileTree projectName="example" projectDir="/srv/example" hostId="first" stackId="first~example" active="compose" composeDirty={false} envDirty={false} model={null} composeFile="repo/docker-compose.yml" onOpen={() => {}} />, createDemoAdapter());
  expect(screen.queryByText("repo/docker-compose.yml") !== null).toBe(true);
  expect(screen.queryByText("compose.yaml") === null).toBe(true);
});

function Hint({ stack }: { stack: Stack }) { return <p>{useStackDefinitionHint(stack)}</p>; }

it("explains an unsupported COMPOSE_FILE selection in a full sentence", () => {
  renderWithApp(<Hint stack={{ definitionHint: "definition-invalid", definitionReason: "compose.selection-unsupported" } as Stack} />, createDemoAdapter());
  expect(screen.queryByText(/außerhalb des Stack-Ordners/) !== null).toBe(true);
});
