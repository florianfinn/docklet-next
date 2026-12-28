// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original completeness check for streamed archives and volume copies.

package volumes

import (
	"archive/tar"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"log/slog"
	"path"
	"strings"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/volumehelper"
	dto "github.com/florianfinn/docklet-next/types/backup"
)

// ErrIncompleteArchive reports a stream that ended before the tar end-of-archive blocks.
var ErrIncompleteArchive = errors.New("archive stream ended before the tar end-of-archive blocks")

// VerifyArchive reads r to its end and accepts it when the tar reader stops at its end-of-archive
// blocks before the stream ends; only zero record padding may follow them. visit gets each entry name.
func VerifyArchive(r io.Reader, visit func(name string)) error {
	source := &endAwareReader{r: r}
	archive := tar.NewReader(source)
	for {
		header, err := archive.Next()
		if err == nil {
			if visit != nil {
				visit(header.Name)
			}
			_, err = io.Copy(io.Discard, archive)
		}
		switch {
		case err == io.EOF && !source.ended:
			return zeroPadding(r)
		case err == io.EOF || errors.Is(err, io.ErrUnexpectedEOF):
			return ErrIncompleteArchive
		case err != nil:
			return err
		}
	}
}

type endAwareReader struct {
	r     io.Reader
	ended bool
}

func (e *endAwareReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err == io.EOF {
		e.ended = true
	}
	return n, err
}

func zeroPadding(r io.Reader) error {
	buffer, zero := make([]byte, 32<<10), make([]byte, 32<<10)
	var err error
	for {
		n, readErr := r.Read(buffer)
		if err == nil && !bytes.Equal(buffer[:n], zero[:n]) {
			err = errors.New("archive stream carries data after the tar end-of-archive blocks")
		}
		if readErr == io.EOF {
			return err
		}
		if readErr != nil {
			return readErr
		}
	}
}

// copiedEntries remembers the entries of a copy stream as hashes, so large volumes stay cheap.
type copiedEntries struct {
	seed  maphash.Seed
	names map[uint64]struct{}
}

func newCopiedEntries() *copiedEntries {
	return &copiedEntries{seed: maphash.MakeSeed(), names: map[uint64]struct{}{}}
}

// add records a name line by line, because a listing prints a name with a line break as several lines.
func (c *copiedEntries) add(name string) {
	for line := range strings.SplitSeq(path.Clean("./"+name), "\n") {
		c.names[maphash.String(c.seed, line)] = struct{}{}
	}
}

func (c *copiedEntries) has(line string) bool {
	_, found := c.names[maphash.String(c.seed, strings.TrimPrefix(line, "./"))]
	return found
}

// verifyVolumeCopy compares the entries of the copy stream with a listing of the source volume. The
// daemon skips a source file that it cannot read and still ends the stream normally. Sockets are
// skipped by design; an application creates them again.
func verifyVolumeCopy(ctx context.Context, dockerClient *client.Client, image, sourceVolume string, copied *copiedEntries) error {
	const batch = 100
	var absent, missing []string
	complete := false
	check := func() (err error) {
		missing, err = withoutSockets(ctx, dockerClient, image, sourceVolume, absent)
		absent = nil
		return err
	}
	err := helperLines(ctx, dockerClient, image, sourceVolume, []string{"find", "."}, false, func(line string) error {
		complete = complete || line == "."
		if line != "" && !copied.has(line) {
			absent = append(absent, line)
		}
		if len(absent) < batch || len(missing) > 0 {
			return nil
		}
		return check()
	})
	if err == nil && !complete {
		err = errors.New("the listing has no beginning")
	}
	if err == nil && len(missing) == 0 {
		err = check()
	}
	if err != nil {
		return fmt.Errorf("list source volume: %w", err)
	}
	if len(missing) > 0 {
		slog.ErrorContext(ctx, "volume copy lacks source files; the source stays", "volume", sourceVolume, "files", strings.Join(missing, ", "))
		return dto.NewProblem(409, "volume.copy-incomplete", nil)
	}
	return nil
}

// withoutSockets drops the names that are sockets in the source volume.
func withoutSockets(ctx context.Context, dockerClient *client.Client, image, sourceVolume string, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	var kinds []string
	err := helperLines(ctx, dockerClient, image, sourceVolume, append([]string{"stat", "-c", "%F", "--"}, names...), true, func(line string) error {
		kinds = append(kinds, line)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(kinds) != len(names) {
		// An entry disappeared meanwhile, so the volume is in use and the copy is not a stable state.
		return names, nil
	}
	var kept []string
	for i, name := range names {
		if kinds[i] != "socket" {
			kept = append(kept, name)
		}
	}
	return kept, nil
}

// helperLines runs a command on the read-only source volume and passes each output line to visit. It
// reads the attached output: a container log would change names that are not valid UTF-8 and can
// lose its first lines. With partial, a failed command still answers; its caller checks the output.
func helperLines(ctx context.Context, dockerClient *client.Client, image, sourceVolume string, command []string, partial bool, visit func(string) error) error {
	created, err := dockerClient.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &container.Config{Image: image, Cmd: command, WorkingDir: projectVolumeCopyMountPathInternal, NetworkDisabled: true, Labels: volumehelper.Labels(),
			AttachStdout: true, AttachStderr: true},
		HostConfig: &container.HostConfig{Binds: []string{sourceVolume + ":" + projectVolumeCopyMountPathInternal + ":ro"}},
	})
	if err != nil {
		return err
	}
	defer removeHelper(ctx, dockerClient, created.ID)
	attached, err := dockerClient.ContainerAttach(ctx, created.ID, client.ContainerAttachOptions{Stream: true, Stdout: true, Stderr: true})
	if err != nil {
		return err
	}
	defer attached.Close()
	defer context.AfterFunc(ctx, attached.Close)()
	wait := dockerClient.ContainerWait(ctx, created.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := dockerClient.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return err
	}

	lines, writer := io.Pipe()
	defer func() { _ = lines.Close() }()
	go func() {
		_, copyErr := stdcopy.StdCopy(writer, io.Discard, attached.Reader)
		_ = writer.CloseWithError(copyErr)
	}()
	reader := bufio.NewReader(lines)
	for {
		line, readErr := reader.ReadString('\n')
		if line = strings.TrimSuffix(line, "\n"); line != "" || readErr == nil {
			if err := visit(line); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return cmp.Or(ctx.Err(), readErr)
		}
	}
	select {
	case err := <-wait.Error:
		return cmp.Or(err, errors.New("helper ended without a result"))
	case status := <-wait.Result:
		if status.StatusCode != 0 && !partial {
			return fmt.Errorf("helper exited with code %d", status.StatusCode)
		}
	}
	return nil
}
