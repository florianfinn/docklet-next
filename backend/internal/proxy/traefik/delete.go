// Source: docklet-next/issues/684
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original verified-current Traefik route deletion.

package traefik

import (
	dto "github.com/florianfinn/docklet-next/types/proxy"
	"go.yaml.in/yaml/v4"
)

// removeDefinition removes one leaf and every ancestor mapping it leaves empty,
// avoiding standalone sections that Traefik rejects; an ancestor that still
// holds another entry stays.
func removeDefinition(d *document, target string, names ...string) (*document, error) {
	chain := []*yaml.Node{d.root}
	for _, name := range names[:len(names)-1] {
		child := field(chain[len(chain)-1], name)
		if child == nil {
			return d, nil
		}
		chain = append(chain, child)
	}
	key := len(names) - 1
	for key > 0 && len(chain[key].Content) == 2 {
		key--
	}
	parent := chain[key]
	for j := 0; j < len(parent.Content); j += 2 {
		if parent.Content[j].Value == names[key] {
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

// referencedElsewhere reports a service named by any other service or
// middleware in the graph (weighted, mirroring, failover, errors and the like).
func referencedElsewhere(docs map[string]*document, file, service string) bool {
	var found func(n *yaml.Node) bool
	found = func(n *yaml.Node) bool {
		if n == nil {
			return false
		}
		if n.Kind == yaml.ScalarNode {
			return fileName(n.Value) == service
		}
		for i, child := range n.Content {
			if n.Kind == yaml.MappingNode && i%2 == 0 {
				continue
			}
			if found(child) {
				return true
			}
		}
		return false
	}
	for p, doc := range docs {
		if found(at(doc.root, "http", "middlewares")) {
			return true
		}
		services := at(doc.root, "http", "services")
		for _, key := range keys(services) {
			if (p != file || key != service) && found(field(services, key)) {
				return true
			}
		}
	}
	return false
}

func (e *engine) deleteRoute(docs map[string]*document, d *document, current dto.File, route dto.Route) (string, bool, error) {
	eligible := current.Owned && current.LastVerifiedHash != "" && current.LastVerifiedHash == current.Hash && route.ServiceFile == current.Path
	for _, id := range route.Dependants {
		if id != route.ID {
			eligible = false
		}
	}
	if eligible && referencedElsewhere(docs, current.Path, fileName(route.Service)) {
		eligible = false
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
