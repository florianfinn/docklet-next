// Source: getarcaneapp/kit/sys/cgroup/cgroup_test.go
// Revision: cefb3a12f0e22cbd2123d51cf397508db9aedcf8
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Own test for the container path of b2b53b9.

package cgroup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadMemoryStatValue(t *testing.T) {
	// Trimmed cgroup memory.stat: flat "key value" lines.
	const memoryStat = `anon 1048576
file 2097152
inactive_file 524288
active_file 1572864
total_inactive_file 786432
`
	path := filepath.Join(t.TempDir(), "memory.stat")
	require.NoError(t, os.WriteFile(path, []byte(memoryStat), 0o600))

	// Exact key match: inactive_file must not be shadowed by total_inactive_file.
	value, err := readMemoryStatValueInternal(path, "inactive_file")
	require.NoError(t, err)
	require.Equal(t, int64(524288), value)

	value, err = readMemoryStatValueInternal(path, "total_inactive_file")
	require.NoError(t, err)
	require.Equal(t, int64(786432), value)
}

func TestReadMemoryStatValue_MissingKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.stat")
	require.NoError(t, os.WriteFile(path, []byte("anon 1048576\n"), 0o600))

	_, err := readMemoryStatValueInternal(path, "inactive_file")
	require.Error(t, err)
}

func TestParseARCStats(t *testing.T) {
	// Abbreviated kstat dump: rows are "name type data".
	const arcstats = `13 1 0x01 98 26656 5560875779 158279494432
name                            type data
hits                            4    1234567
misses                          4    89012
c_min                           4    1073741824
c_max                           4    8589934592
size                            4    7516192768
`
	// size (7 GiB) - c_min (1 GiB) = 6 GiB reclaimable.
	require.Equal(t, uint64(6442450944), parseARCStats(strings.NewReader(arcstats)))
}

func TestParseARCStats_ClampsAndHandlesMissing(t *testing.T) {
	// No arcstats content (non-ZFS host): nothing reclaimable.
	require.Equal(t, uint64(0), parseARCStats(strings.NewReader("")))

	// ARC already at its floor (size <= c_min): clamped to 0, never underflows.
	const atFloor = `size  4  1073741824
c_min 4  1073741824
`
	require.Equal(t, uint64(0), parseARCStats(strings.NewReader(atFloor)))
}

func TestContainerIDFromMountInfo(t *testing.T) {
	const id, other = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	foreign := "899 880 0:120 /containers/" + other + "/data /srv/data rw - zfs pool/docker rw\n"
	for name, tc := range map[string]struct{ data, want string }{
		"default data root": {"900 880 0:120 /var/lib/docker/containers/" + id + "/resolv.conf /etc/resolv.conf rw - ext4 /dev/sda1 rw\n", id},
		"own filesystem":    {foreign + "900 880 0:120 /containers/" + id + "/hostname /etc/hostname rw - zfs pool/docker rw\n", id},
		"other source":      {"900 880 0:120 / /etc/hostname rw - ext4 /containers/" + other + "/image rw\n", ""},
		"operator folder":   {foreign, ""},
		"no container ID":   {"900 880 0:120 /containers/short/hostname /etc/hostname rw - zfs pool/docker rw\n", ""},
	} {
		if got := containerIDFromMountInfo(tc.data); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
