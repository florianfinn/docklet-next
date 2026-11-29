// Source: docklet-next/issues/684
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original verified-current Traefik route deletion.

package traefik

import (
	dto "github.com/florianfinn/docklet-next/types/proxy"
)

// removeDefinition prunes empty ancestor mappings, avoiding standalone sections
// that Traefik rejects. Each edit is applied before calculating the next span.
func removeDefinition(d *document, target string, names ...string) (*document, error) {
	parent := d.root
	for len(names) > 1 {
		child := field(parent, names[0])
		if len(child.Content) == 2 {
			break
		}
		parent, names = child, names[1:]
	}
	for j := 0; j < len(parent.Content); j += 2 {
		if parent.Content[j].Value == names[0] {
			ed, err := d.remove(parent, j)
			if err != nil {
				return nil, err
			}
			text, err := d.apply([]edit{ed})
			if err != nil {
				return nil, err
			}
			return parseDocument(text, target)
		}
	}
	return d, nil
}

func (e *engine) deleteRoute(d *document, current dto.File, route dto.Route) (string, bool, error) {
	eligible := current.Owned && current.LastVerifiedHash != "" && current.LastVerifiedHash == current.Hash && route.ServiceFile == current.Path
	for _, id := range route.Dependants {
		if id != route.ID {
			eligible = false
		}
	}
	var err error
	if eligible {
		d, err = removeDefinition(d, current.Path, "http", "services", fileName(route.Service))
		if err != nil {
			return "", true, err
		}
	}
	d, err = removeDefinition(d, current.Path, "http", "routers", route.Name)
	if err != nil {
		return "", true, err
	}
	if eligible && len(d.root.Content) == 0 {
		return "", false, nil
	}
	return d.text, true, nil
}
