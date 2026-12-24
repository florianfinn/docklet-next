// Source: docklet-next/backend/internal/notification/outbox_text.go
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original Discord card content, link and delivery tests.

package notification

import (
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/notification/notificationoutbox"
	"github.com/stretchr/testify/require"
)

// Payloads follow the real producers, like the text cases.
func TestOutboxCardFocusesOnTheResource(t *testing.T) {
	const base = "https://docklet.example.com"
	for _, c := range []struct {
		event             string
		payload           database.JSON
		level             noticeLevel
		title, text, host string
		path              string
	}{
		{"container_unhealthy", database.JSON{"container": "app", "stack": "web", "reason": "health", "minutes": float64(10), "output": "status 503"}, levelError, "app is unhealthy", "Healthcheck failing for 10 min", "Example", "/containers/env-1~app"},
		{"container_unhealthy", database.JSON{"container": "app", "reason": "restart-loop", "restarts": float64(4)}, levelError, "app keeps restarting", "4 restarts in 10 min", "Example", "/containers/env-1~app"},
		{"container_unhealthy", database.JSON{"container": "app", "reason": "health", "outcome": "recovered", "minutes": float64(11)}, levelOK, "app is healthy again", "Healthcheck passing again after 11 min", "Example", "/containers/env-1~app"},
		{"container_unhealthy", database.JSON{"container": "app", "reason": "restart-loop", "outcome": "recovered", "minutes": float64(11)}, levelOK, "app is running again", "Restarting stopped after 11 min", "Example", "/containers/env-1~app"},
		{"deploy_failed", database.JSON{"stack": "web", "stackId": "p-1", "operation": "redeploy-project", "reason": "runtime.failed"}, levelError, "Redeploy failed: web", "The deployment failed", "Example", "/stacks/env-1~p-1"},
		{"deploy_failed", database.JSON{"stack": "web", "operation": "redeploy-project", "reason": "runtime.failed"}, levelError, "Redeploy failed: web", "The deployment failed", "Example", "/stacks"},
		{"deploy_failed", database.JSON{"container": "app", "operation": "update-container", "reason": "runtime.failed"}, levelError, "Update failed: app", "The deployment failed", "Example", "/containers/env-1~app"},
		{"deploy_failed", database.JSON{"stack": "web", "stackId": "p-1", "operation": "update-project", "reason": "auto-restored", "recovery": "restored", "scheduled": true}, levelError, "Scheduled update failed: web", "The previous version is running again.\n" + volumeSentence, "Example", "/stacks/env-1~p-1"},
		{"backup_failed", database.JSON{"operation": "restore", "volume": "data", "reason": "backup.failed"}, levelError, "Restore failed: data", "The backup failed", "Example", "/backups"},
		{"host_offline", database.JSON{"outcome": "offline"}, levelError, "Example is offline", "", "", "/hosts"},
		{"host_offline", database.JSON{"outcome": "online"}, levelOK, "Example is back online", "", "", "/hosts"},
		{"auto_heal", database.JSON{"container": "app", "outcome": "restarted"}, levelWarning, "Auto Heal restarted app", "", "Example", "/containers/env-1~app"},
		{"auto_heal", database.JSON{"container": "app", "outcome": "restart-failed"}, levelError, "Auto Heal could not restart app", "", "Example", "/containers/env-1~app"},
		{"auto_heal", database.JSON{"container": "app", "outcome": "limit-reached", "restarts": float64(3), "windowMinutes": float64(60)}, levelError, "Auto Heal restart limit reached: app", "3 restarts in 60 min; healing is paused for this container", "Example", "/containers/env-1~app"},
		{"sustained_load", database.JSON{"metric": "memory", "percent": 97.0, "threshold": 90.0, "minutes": float64(5), "container": "app"}, levelWarning, "High memory load: app", "97% for 5 min (threshold 90%)", "Example", "/containers/env-1~app"},
		{"sustained_load", database.JSON{"metric": "cpu", "percent": 95.0, "threshold": 90.0, "minutes": float64(5), "container": ""}, levelWarning, "High CPU load: Example", "95% for 5 min (threshold 90%)", "", "/dashboard"},
	} {
		row := notificationoutbox.Row{Event: c.event, EnvironmentID: "env-1", Payload: c.payload}
		card := outboxCard(row, "Example", base)
		require.Equal(t, c.title, card.Title)
		require.Equal(t, c.text, card.Text, c.title)
		require.Equal(t, c.host, card.Host, c.title)
		require.Equal(t, c.level, noticeLevel{card.Icon, card.Color}, c.title)
		require.Equal(t, base+c.path, card.URL, c.title)
		output, _ := c.payload["output"].(string)
		require.Equal(t, output, card.Output, c.title)
		require.Empty(t, outboxCard(row, "Example", "").URL, c.title)
	}
}

func TestDiscordOutboxNoticeIsSentAsCard(t *testing.T) {
	db, s := setupNotificationTestServiceInternal(t)
	t.Setenv("APP_URL", "https://docklet.example.com")
	s.config = &config.Config{AppUrl: "https://docklet.example.com"}
	require.NoError(t, db.AutoMigrate(&notificationoutbox.Row{}, &notificationoutbox.Availability{}))
	got := captureOutgoing(t, `{}`, nil)
	require.NoError(t, db.Create(&NotificationSettings{Name: "discord", Provider: "discord", Enabled: true, Config: database.JSON{"webhookId": "123456789012345678", "token": "example", "username": "Example", "events": map[string]bool{"container_unhealthy": true}}}).Error)
	now := time.Now().UTC()
	require.NoError(t, notificationoutbox.Insert(db.DB, notificationoutbox.Row{ID: "health", Event: "container_unhealthy", EnvironmentID: "0", DedupKey: "health", Payload: database.JSON{"host": "Example", "container": "app", "reason": "health", "minutes": 10, "output": "status 503"}, CreatedAt: now}))
	require.NoError(t, s.DeliverPending(t.Context(), now))
	request := outgoing(t, got)
	require.Equal(t, "/api/webhooks/123456789012345678/example", request.URL.Path)
	body, err := io.ReadAll(request.Body)
	require.NoError(t, err)
	want, err := json.Marshal(map[string]any{"username": "Example", "embeds": []any{map[string]any{
		"title": "🔴 app is unhealthy", "description": "Healthcheck failing for 10 min", "url": "https://docklet.example.com/containers/0~app", "color": 0xED4245,
		"fields": []any{map[string]any{"name": "Host", "value": "Example"}, map[string]any{"name": "Last check output", "value": "```\nstatus 503\n```"}},
		"footer": map[string]any{"text": "Docklet"}, "timestamp": now.Format(time.RFC3339),
	}}})
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(body))
}
