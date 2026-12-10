// Source: docklet-next/docs/design/local-image-rebuild-hints.md
// Revision: eb71e97b06087e5fc80b4fe82b820e87c0810631
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original projection of container-specific rebuild guidance; #747 source line after the details.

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
  // The list advice has no Compose mapping, so the source line waits for the details (#747).
  return <UpdatePanel hostId={hostId} update={shown} onNavigate={onNavigate} adviceSourcePending={update.state === "local" && detail.isPending} />;
}
