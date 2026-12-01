// Source: docklet-next/docs/design/local-image-rebuild-hints.md
// Revision: eb71e97b06087e5fc80b4fe82b820e87c0810631
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original projection of container-specific rebuild guidance.

import { inventoryId } from "@/data/http/inventory-mapping";
import { useContainerHealth } from "@/data/queries";
import type { ContainerInfo } from "@/domain/model";
import { UpdatePanel } from "@/shared/components/updates/update-panel";

export function ContainerUpdatePanel({ container, onNavigate }: { container: ContainerInfo; onNavigate?: () => void }) {
  const { id, hostId, imageId, update, inventory } = container;
  const detail = useContainerHealth(id, update.state === "local");
  const advice = detail.data?.rebuildAdvice;
  const detailAdvice = advice && imageId === inventoryId(hostId, advice.imageId) ? advice : undefined;
  // A replayed list or detail still supplies scan evidence, but cannot supply commands.
  const stale = update.stale || inventory?.stale || detail.data?.stale || detail.isError;
  const shown = update.state === "local"
    ? { ...update, stale, rebuildAdvice: detailAdvice ?? update.rebuildAdvice }
    : update;
  return <UpdatePanel update={shown} onNavigate={onNavigate} />;
}
