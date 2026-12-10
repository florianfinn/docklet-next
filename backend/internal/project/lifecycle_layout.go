// Source: docklet-next/issues/406
// Revision: 6e3afa6a78f4f60ffd74858d9a1eaefbb1b73bda
// Retrieved: 2026-11-12
// License: Apache-2.0
// Deviations: Original typed refusal for stack layouts updates cannot load; #833 detects a subfolder base from the selected file.

package project

import (
	"context"
	"path/filepath"
)

// nestedComposeBase reports a selected base file in a subfolder of the stack root.
func nestedComposeBase(root, file string) bool {
	rel, err := filepath.Rel(root, file)
	return err == nil && filepath.Dir(rel) != "."
}

// UpdateLayoutRefusal checks only the Compose selection, so update checks refuse
// a stack whose base file sits in a subfolder before reading its services.
func (s *ProjectService) UpdateLayoutRefusal(ctx context.Context, id string) error {
	p, err := s.GetProjectFromDatabaseByID(ctx, id)
	if err != nil || p == nil {
		return nil
	}
	if file, err := s.ResolveProjectComposeFile(ctx, p); err == nil && nestedComposeBase(p.Path, file) {
		return bindingFailure("", "nested-compose-file")
	}
	return nil
}
