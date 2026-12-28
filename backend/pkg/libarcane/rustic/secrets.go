// Source: getarcaneapp/arcane/backend/pkg/rustic/run.go
// Revision: 692f2553ec364c4d2964ee3e5c301e9c7fcc282d
// Retrieved: 2026-12-27
// License: BSD-3-Clause
// Deviations: Copies into the engine container itself; Docklet mounts nothing below a read-only mount.

package rustic

import (
	"archive/tar"
	"bytes"
	"context"
	"slices"

	"github.com/moby/moby/client"
)

const (
	keyFilesDir        = "docklet-engine-keys"
	currentKeyFile     = "password"
	replacementKeyFile = "new-password"

	// ExitIncompleteSnapshot is the exit code of a backup that stored a snapshot without the source
	// files it could not read.
	ExitIncompleteSnapshot int64 = 3
)

// secretFiles returns the command with a replacement password moved to a file, and the files to copy.
func secretFiles(password string, command []string) ([]string, map[string]string) {
	files := map[string]string{currentKeyFile: password}
	command = slices.Clone(command)
	if i := slices.Index(command, "--new-password"); i >= 0 && i+1 < len(command) {
		files[replacementKeyFile] = command[i+1]
		command[i], command[i+1] = "--new-password-file", "/"+keyFilesDir+"/"+replacementKeyFile
	}
	return command, files
}

func copySecrets(ctx context.Context, dockerClient *client.Client, containerID string, files map[string]string) error {
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	if err := writer.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: keyFilesDir + "/", Mode: 0o700}); err != nil {
		return err
	}
	for name, content := range files {
		if err := writer.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: keyFilesDir + "/" + name, Mode: 0o600, Size: int64(len(content))}); err != nil {
			return err
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			return err
		}
	}
	if err := writer.Close(); err != nil {
		return err
	}
	_, err := dockerClient.CopyToContainer(ctx, containerID, client.CopyToContainerOptions{DestinationPath: "/", Content: &archive})
	return err
}
