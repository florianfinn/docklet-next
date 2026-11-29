// Source: docklet-next/docs/design/acfs-readoption.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original compatibility layer keeping the v0.6.2 package-level API over Root.

package acfs

import (
	"context"
	"io"
	"os"

	acfstypes "go.getarcane.app/acfs/types"
)

// The functions below keep the v0.6.2 signatures for Docklet callers. Each one
// confines rootPath through Root and passes zero (unlimited) options unless the
// old signature carried them.

func Apply(ctx context.Context, rootPath, stagingPath string, manifest acfstypes.ApplyManifest) (int, error) {
	return Root{Path: rootPath}.Apply(ctx, Root{Path: stagingPath}, manifest)
}

func CopyDir(ctx context.Context, sourceRootPath, destinationRootPath string, options acfstypes.CopyOptions) (acfstypes.CopyResult, error) {
	return Root{Path: sourceRootPath}.CopyTo(ctx, Root{Path: destinationRootPath}, options)
}

func MirrorDir(ctx context.Context, sourceRootPath, destinationRootPath string, options acfstypes.MirrorOptions) error {
	return Root{Path: sourceRootPath}.MirrorTo(ctx, Root{Path: destinationRootPath}, options)
}

func Exists(ctx context.Context, rootPath, logicalPath string) (bool, error) {
	return Root{Path: rootPath}.Exists(ctx, logicalPath)
}

func List(ctx context.Context, rootPath, logicalPath string) ([]acfstypes.Entry, error) {
	return Root{Path: rootPath}.List(ctx, logicalPath)
}

func ListEach(ctx context.Context, rootPath, logicalPath string, visit func(acfstypes.Entry) error) error {
	_, err := Root{Path: rootPath}.ListEach(ctx, logicalPath, acfstypes.ListOptions{}, visit)
	return err
}

func LogicalPath(rootPath, absPath string) (string, error) {
	return Root{Path: rootPath}.LogicalPath(absPath)
}

func Mkdir(ctx context.Context, rootPath, logicalPath string, mode os.FileMode) error {
	return Root{Path: rootPath}.Mkdir(ctx, logicalPath, mode)
}

func MkdirAll(ctx context.Context, rootPath, logicalPath string, mode os.FileMode) error {
	return Root{Path: rootPath}.MkdirAll(ctx, logicalPath, mode)
}

func MkdirTemp(ctx context.Context, rootPath, logicalDir, pattern string) (string, error) {
	return Root{Path: rootPath}.MkdirTemp(ctx, logicalDir, pattern)
}

func OpenRead(ctx context.Context, rootPath, logicalPath string, maxBytes int64) (io.ReadCloser, int64, error) {
	return Root{Path: rootPath}.OpenRead(ctx, logicalPath, maxBytes)
}

func OpenReadSeek(ctx context.Context, rootPath, logicalPath string) (io.ReadSeekCloser, int64, error) {
	return Root{Path: rootPath}.OpenReadSeek(ctx, logicalPath)
}

func ReadFile(ctx context.Context, rootPath, logicalPath string) ([]byte, error) {
	return Root{Path: rootPath}.ReadFile(ctx, logicalPath)
}

func ReadTo(ctx context.Context, rootPath, logicalPath string, destination io.Writer, maxBytes int64) (int64, error) {
	return Root{Path: rootPath}.ReadTo(ctx, logicalPath, destination, maxBytes)
}

func Remove(ctx context.Context, rootPath, logicalPath string) error {
	return Root{Path: rootPath}.Remove(ctx, logicalPath)
}

func RemoveAll(ctx context.Context, rootPath, logicalPath string) error {
	return Root{Path: rootPath}.RemoveAll(ctx, logicalPath)
}

func Rename(ctx context.Context, rootPath, sourceLogical, targetLogical string) error {
	return Root{Path: rootPath}.Rename(ctx, sourceLogical, targetLogical)
}

func Stat(ctx context.Context, rootPath, logicalPath string, followFinal bool) (acfstypes.Entry, error) {
	return Root{Path: rootPath}.Stat(ctx, logicalPath, acfstypes.StatOptions{FollowFinal: followFinal})
}

func Walk(ctx context.Context, rootPath, logicalPath string, visit func(acfstypes.Entry) error) error {
	_, err := Root{Path: rootPath}.Walk(ctx, logicalPath, acfstypes.WalkOptions{}, visit)
	return err
}

func WalkBounded(ctx context.Context, rootPath, logicalPath string, options acfstypes.WalkOptions, visit func(acfstypes.Entry) error) (acfstypes.WalkResult, error) {
	return Root{Path: rootPath}.Walk(ctx, logicalPath, options, visit)
}

func Write(ctx context.Context, rootPath, logicalPath string, data []byte, options WriteOptions) error {
	return Root{Path: rootPath}.Write(ctx, logicalPath, data, options)
}

func WriteAt(ctx context.Context, rootPath, logicalPath string, offset int64, data []byte) error {
	return Root{Path: rootPath}.WriteAt(ctx, logicalPath, offset, data)
}

func WriteFrom(ctx context.Context, rootPath, logicalPath string, source io.Reader, expectedSize int64, mode os.FileMode) (int64, error) {
	return Root{Path: rootPath}.WriteFrom(ctx, logicalPath, source, WriteFromOptions{Size: expectedSize, Mode: mode})
}
