// Source: getarcaneapp/kit/acfs/acfs_test.go
// Revision: 5abe520b6ee943c939de1bcc09b560138c2973b6
// Retrieved: 2026-11-29
// License: BSD-3-Clause
// Deviations: Local module identity go.getarcane.app/acfs and adopted Kit import paths;
// benchmarks split from acfs_test.go to stay below 1,000 lines.

package acfs

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	acfstypes "go.getarcane.app/acfs/types"
)

func writeBenchmarkEntries(b *testing.B, directory string, count int) {
	b.Helper()
	for index := range count {
		writeFixtureFile(b, filepath.Join(directory, fmt.Sprintf("entry-%06d", index)), "x", 0o600)
	}
}

func writeBenchmarkPayload(b *testing.B, filename string, size int) {
	b.Helper()
	writeFixtureFile(b, filename, strings.Repeat("x", size), 0o600)
}

func BenchmarkList(b *testing.B) {
	for _, size := range []int{10, 100, 1_000, 10_000, 100_000} {
		b.Run(fmt.Sprintf("entries-%d", size), func(b *testing.B) {
			root := b.TempDir()
			writeBenchmarkEntries(b, root, size)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := (Root{Path: root}).List(b.Context(), "/"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkListEach(b *testing.B) {
	root := b.TempDir()
	writeBenchmarkEntries(b, root, 1_000)
	b.ReportAllocs()
	for b.Loop() {
		_, err := Root{Path: root}.ListEach(b.Context(), "/", acfstypes.ListOptions{}, func(acfstypes.Entry) error {
			return nil
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWalk(b *testing.B) {
	// 6 + 36 + 216 directories and 1728 files: 1986 entries, depth 4.
	root := b.TempDir()
	for first := range 6 {
		for second := range 6 {
			for third := range 6 {
				directory := filepath.Join(root, fmt.Sprintf("a%d", first), fmt.Sprintf("b%d", second), fmt.Sprintf("c%d", third))
				if err := os.MkdirAll(directory, 0o755); err != nil {
					b.Fatal(err)
				}
				writeBenchmarkEntries(b, directory, 8)
			}
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		result, err := Root{Path: root}.Walk(b.Context(), "/", acfstypes.WalkOptions{}, func(acfstypes.Entry) error {
			return nil
		})
		if err != nil {
			b.Fatal(err)
		}
		if result.Count != 1_986 {
			b.Fatalf("Walk count = %d, want 1986", result.Count)
		}
	}
}

func newStatBenchmarkRoot(b *testing.B) Root {
	b.Helper()
	root := b.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "project", "config"), 0o755); err != nil {
		b.Fatal(err)
	}
	writeBenchmarkPayload(b, filepath.Join(root, "project", "config", "compose.yaml"), 4<<10)
	if err := os.Symlink("project/config/compose.yaml", filepath.Join(root, "compose.yaml")); err != nil {
		b.Fatal(err)
	}
	return Root{Path: root}
}

func BenchmarkStat(b *testing.B) {
	root := newStatBenchmarkRoot(b)
	b.Run("no-follow", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := root.Stat(b.Context(), "/project/config/compose.yaml", acfstypes.StatOptions{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("follow-symlink", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := root.Stat(b.Context(), "/compose.yaml", acfstypes.StatOptions{FollowFinal: true}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("parallel", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				if _, err := root.Stat(b.Context(), "/project/config/compose.yaml", acfstypes.StatOptions{}); err != nil {
					b.Error(err)
					return
				}
			}
		})
	})
}

func BenchmarkExists(b *testing.B) {
	root := newStatBenchmarkRoot(b)
	b.ReportAllocs()
	for b.Loop() {
		exists, err := root.Exists(b.Context(), "/project/config/compose.yaml")
		if err != nil || !exists {
			b.Fatalf("Exists = %v, %v", exists, err)
		}
	}
}

func BenchmarkReadFile(b *testing.B) {
	for _, size := range []int{4 << 10, 10 << 20} {
		b.Run(fmt.Sprintf("bytes-%d", size), func(b *testing.B) {
			root := b.TempDir()
			writeBenchmarkPayload(b, filepath.Join(root, "payload"), size)
			b.ReportAllocs()
			b.SetBytes(int64(size))
			for b.Loop() {
				if _, err := (Root{Path: root}).ReadFile(b.Context(), "/payload"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("parallel-bytes-4096", func(b *testing.B) {
		root := b.TempDir()
		writeBenchmarkPayload(b, filepath.Join(root, "payload"), 4<<10)
		b.ReportAllocs()
		b.SetBytes(4 << 10)
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				if _, err := (Root{Path: root}).ReadFile(b.Context(), "/payload"); err != nil {
					b.Error(err)
					return
				}
			}
		})
	})
}

func BenchmarkOpenRead(b *testing.B) {
	const size = 10 << 20
	root := b.TempDir()
	writeBenchmarkPayload(b, filepath.Join(root, "payload"), size)
	b.ReportAllocs()
	b.SetBytes(size)
	for b.Loop() {
		reader, _, err := Root{Path: root}.OpenRead(b.Context(), "/payload", 0)
		if err != nil {
			b.Fatal(err)
		}
		_, err = io.Copy(io.Discard, reader)
		if err != nil {
			b.Fatal(err)
		}
		err = reader.Close()
		if err != nil {
			b.Fatal(err)
		}
	}
}

func (zeroReader) Read(buffer []byte) (int, error) {
	clear(buffer)
	return len(buffer), nil
}

func BenchmarkReadTo(b *testing.B) {
	for _, size := range []int64{1 << 20, 100 << 20} {
		b.Run(fmt.Sprintf("bytes-%d", size), func(b *testing.B) {
			root := b.TempDir()
			file, err := os.Create(filepath.Join(root, "payload"))
			if err != nil {
				b.Fatal(err)
			}
			err = file.Truncate(size)
			if err != nil {
				b.Fatal(err)
			}
			err = file.Close()
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(size)
			for b.Loop() {
				_, err = Root{Path: root}.ReadTo(b.Context(), "/payload", io.Discard, 0)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkWrite(b *testing.B) {
	payloads := [2][]byte{bytes.Repeat([]byte("a"), 4<<10), bytes.Repeat([]byte("b"), 4<<10)}
	for _, inPlace := range []bool{false, true} {
		b.Run(fmt.Sprintf("bytes-4096-in-place-%t", inPlace), func(b *testing.B) {
			root := Root{Path: b.TempDir()}
			b.ReportAllocs()
			b.SetBytes(4 << 10)
			iteration := 0
			for b.Loop() {
				// Alternate contents so in-place writes never take the identical-file shortcut.
				err := root.Write(b.Context(), "/payload", payloads[iteration%2], WriteOptions{Mode: 0o600, InPlace: inPlace})
				if err != nil {
					b.Fatal(err)
				}
				iteration++
			}
		})
	}
}

func BenchmarkWriteFrom(b *testing.B) {
	for _, size := range []int64{1 << 20, 100 << 20} {
		b.Run(fmt.Sprintf("bytes-%d", size), func(b *testing.B) {
			root := b.TempDir()
			b.ReportAllocs()
			b.SetBytes(size)
			for b.Loop() {
				source := io.LimitReader(zeroReader{}, size)
				if _, err := (Root{Path: root}).WriteFrom(b.Context(), "/payload", source, WriteFromOptions{Size: size, Mode: 0o600}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkMkdirAll(b *testing.B) {
	b.Run("existing", func(b *testing.B) {
		root := Root{Path: b.TempDir()}
		if err := root.MkdirAll(b.Context(), "/a/b/c/d", 0o755); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for b.Loop() {
			if err := root.MkdirAll(b.Context(), "/a/b/c/d", 0o755); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("new-depth-4", func(b *testing.B) {
		root := Root{Path: b.TempDir()}
		b.ReportAllocs()
		iteration := 0
		for b.Loop() {
			if err := root.MkdirAll(b.Context(), fmt.Sprintf("/n%d/b/c/d", iteration), 0o755); err != nil {
				b.Fatal(err)
			}
			iteration++
		}
	})
}

func BenchmarkRemoveAll(b *testing.B) {
	root := Root{Path: b.TempDir()}
	tree := filepath.Join(root.Path, "tree")
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		for directory := range 3 {
			nested := filepath.Join(tree, fmt.Sprintf("dir-%d", directory))
			if err := os.MkdirAll(nested, 0o755); err != nil {
				b.Fatal(err)
			}
			writeBenchmarkEntries(b, nested, 3)
		}
		b.StartTimer()
		if err := root.RemoveAll(b.Context(), "/tree"); err != nil {
			b.Fatal(err)
		}
	}
}
