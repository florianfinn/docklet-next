// Source: docklet-next/issues/886
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original test access to the hub service over a fake tailnet node.

package tailnet

// NewServiceOver builds the hub service over an injected manager and store.
func NewServiceOver(manager *Manager, store *Store) *Service {
	return newService(manager, store, "docklet-hub", "")
}
