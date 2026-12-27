// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original proof that the stored backup row keeps every field of the shared record.

package volume

import (
	"reflect"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/types/backup"
	"github.com/florianfinn/docklet-next/types/volume"
	"github.com/stretchr/testify/require"
)

func TestBackupRecordSurvivesTheStoredRow(t *testing.T) {
	at := time.Now().UTC()
	record := &volume.Backup{ID: "run", UpdatedAt: &at, VolumeName: "data", Size: 6, CreatedAt: at, Status: "partial", Trigger: "scheduled",
		Destination: "local", Format: volume.BackupFormatRustic, SnapshotUnavailableAt: &at, LocalSnapshotID: "snapshot", PolicyID: "policy",
		ErrorCode: "volume.backup.restart-failed", StopContainers: true, StoppedContainers: []volume.StoppedContainer{{ID: "app", Name: "app"}},
		Incomplete: true, Error: "volume.backup.restart-failed", ActivityID: new("activity"), Type: backup.ManagementTypeForPolicy("policy")}
	fields := reflect.ValueOf(*record)
	for i := range fields.NumField() {
		require.False(t, fields.Field(i).IsZero(), "set %s in this test", fields.Type().Field(i).Name)
	}
	require.Equal(t, record, volumeBackupFromRecordInternal(record).recordInternal())
}
