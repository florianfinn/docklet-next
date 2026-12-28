// Source: docklet-next/issues/283
// Revision: 7ccefa10105544af6787161faaf8328e4a44b45f
// Retrieved: 2026-10-28
// License: Apache-2.0
// Deviations: Original bounded volume-engine Docker output and immediate witness hooks.

package rustic

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"slices"

	dto "github.com/florianfinn/docklet-next/types/backup"
)

type volumeOutputKey struct{}
type beforeCreateKey struct{}

func WithVolumeOutputLimit(ctx context.Context) context.Context {
	return context.WithValue(ctx, volumeOutputKey{}, true)
}
func WithBeforeCreate(ctx context.Context, witness func(context.Context) error) context.Context {
	return context.WithValue(ctx, beforeCreateKey{}, witness)
}

// logLevel lets a backup name the source files it could not read; the engine reports them as warnings.
func logLevel(command []string) string {
	if len(command) > 0 && command[0] == "backup" {
		return "warn"
	}
	return "error"
}

const maxDiagnosticBytes = 64 << 10

// diagnosticBuffer keeps the start and the end of the engine's messages. A backup can report every
// unreadable file, and that must not cost the result on stdout.
type diagnosticBuffer struct{ content []byte }

func (b *diagnosticBuffer) Write(p []byte) (int, error) {
	b.content = append(b.content, p...)
	if excess := len(b.content) - maxDiagnosticBytes; excess > 0 {
		b.content = slices.Delete(b.content, maxDiagnosticBytes/2, maxDiagnosticBytes/2+excess)
	}
	return len(p), nil
}

// Reject an oversized frame before reading its payload. stdcopy grows its frame
// buffer from the daemon-provided length, so limiting its destination is too late.
func readVolumeOutput(source io.Reader, listing ...bool) (string, string, error) {
	var stdout bytes.Buffer
	var stderr diagnosticBuffer
	remaining := uint64(dto.MaxVolumeResponseBytes)
	invalid := func(cause error) (string, string, error) {
		return "", "", dto.NewProblem(502, "volume.backup.engine-output-invalid", cause)
	}
	for {
		var header [8]byte
		n, err := io.ReadFull(source, header[:])
		if err == io.EOF && n == 0 {
			return stdout.String(), string(stderr.content), nil
		}
		if err != nil {
			return invalid(err)
		}
		if (header[0] != 1 && header[0] != 2) || header[1] != 0 || header[2] != 0 || header[3] != 0 {
			return invalid(nil)
		}
		size := uint64(binary.BigEndian.Uint32(header[4:]))
		if header[0] == 2 {
			if _, err := io.CopyN(&stderr, source, int64(size)); err != nil {
				return invalid(err)
			}
			continue
		}
		if size > remaining {
			if len(listing) > 0 && listing[0] {
				return "", "", dto.NewProblem(422, "volume.backup.listing-too-large", nil)
			}
			return invalid(nil)
		}
		remaining -= size
		if _, err := io.CopyN(&stdout, source, int64(size)); err != nil {
			return invalid(err)
		}
	}
}

// CommandError keeps bounded daemon diagnostics available to repository-specific
// classification. HTTP producers expose only their typed neutral problem codes.
type CommandError struct {
	ExitCode   int64
	Diagnostic string
}

func (e *CommandError) Error() string {
	return fmt.Sprintf("rustic exited with code %d: %s", e.ExitCode, e.Diagnostic)
}
