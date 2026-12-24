// Source: docklet-next/issues/296
// Revision: a910be6a64e97a4ce3a422f12451a5301b115f7a
// Retrieved: 2026-10-29
// License: Apache-2.0
// Deviations: Original notification and Auto Heal foundation; M19 backend contracts and target identity integration; Discord cards.

package notification

import (
	"context"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/notification/notificationoutbox"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/notifications"
	"gorm.io/gorm"
	"html"
	"strings"
	"time"
)

// DeliverPending runs only through the coordinator-owned delivery job.
func (s *NotificationService) DeliverPending(ctx context.Context, now time.Time) error {
	if s.config != nil && (s.config.AgentMode || s.config.EdgeAgent) {
		return ErrUnauthorizedNotificationDispatch
	}
	db := s.db.WithContext(ctx)
	if err := db.Where("settled_at < ?", now.Add(-30*24*time.Hour)).Delete(&notificationoutbox.Row{}).Error; err != nil {
		return err
	}
	if err := db.Model(&notificationoutbox.Row{}).Where("status IN ? AND created_at < ?", []string{"pending", "sending"}, now.Add(-24*time.Hour)).Updates(map[string]any{"status": "expired", "settled_at": now, "lease_until": nil}).Error; err != nil {
		return err
	}
	if err := db.Model(&notificationoutbox.Row{}).Where("attempts >= 3 AND (status = 'pending' OR (status = 'sending' AND lease_until <= ?))", now).Updates(map[string]any{"status": "failed", "settled_at": now, "lease_until": nil}).Error; err != nil {
		return err
	}
	var rows []notificationoutbox.Row
	if err := db.Where("attempts < 3 AND (status = 'pending' OR (status = 'sending' AND lease_until <= ?))", now).Order("created_at, id").Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.beforeClaim != nil {
			s.beforeClaim()
		}
		lease := now.Add(5 * time.Minute)
		claimed := db.Model(&notificationoutbox.Row{}).Where("id=? AND attempts=? AND (status='pending' OR (status='sending' AND lease_until <= ?))", row.ID, row.Attempts, now).Updates(map[string]any{"status": "sending", "lease_until": lease, "attempts": gorm.Expr("attempts+1")})
		if claimed.Error != nil {
			return claimed.Error
		}
		if claimed.RowsAffected != 1 {
			continue
		}
		row.Attempts++
		delivered, err := s.deliverOutbox(ctx, row)
		status := "sent"
		var settled any = now
		if delivered == 0 {
			if err == nil {
				status = "unconfigured"
			} else if row.Attempts >= 3 {
				status = "failed"
			} else {
				status = "pending"
				settled = nil
			}
		}
		// A prior claimant cannot settle a reclaimed row.
		settle := s.db.WithContext(context.WithoutCancel(ctx)).Model(&notificationoutbox.Row{}).Where("id=? AND status='sending' AND attempts=? AND lease_until=?", row.ID, row.Attempts, lease).Updates(map[string]any{"status": status, "settled_at": settled, "lease_until": nil})
		if settle.Error != nil {
			return settle.Error
		}
	}
	return nil
}
func (s *NotificationService) deliverOutbox(ctx context.Context, row notificationoutbox.Row) (int, error) {
	target := NotificationTarget{EnvironmentID: row.EnvironmentID}
	target.EnvironmentName, _ = row.Payload["host"].(string)
	if target.EnvironmentName == "" {
		t, err := s.resolveNotificationTargetInternal(ctx, row.EnvironmentID)
		if err != nil {
			return 0, err
		}
		target = t
	}
	linkBase := s.LinkBase(ctx)
	text := outboxText(row.Event, target.EnvironmentName, row.Payload, linkBase)
	title := strings.SplitN(text, "\n", 2)[0]
	vars := notifications.EventVars(target.EnvironmentName, target.EnvironmentID, notifications.NotificationEventType(row.Event))
	if reason, ok := row.Payload["reason"].(string); ok && reason != "" {
		vars["reason"] = reason
	}
	content := notifications.Content{Title: title, DefaultTitle: title, Text: map[notifications.MessageFormat]string{}, Vars: vars, DiscordCard: outboxCard(row, target.EnvironmentName, linkBase)}
	for _, f := range []notifications.MessageFormat{notifications.MessageFormatPlain, notifications.MessageFormatMarkdown, notifications.MessageFormatSlack} {
		content.Text[f] = text
	}
	// Telegram HTML keeps literal newlines (it has no <br>); only the email body uses line-break tags.
	escaped := html.EscapeString(text)
	content.Text[notifications.MessageFormatHTML] = escaped
	content.RenderEmail = func() (string, string, error) {
		return title, "<p>" + strings.ReplaceAll(escaped, "\n", "<br>") + "</p>", nil
	}
	return s.notifyEnabledProvidersInternal(ctx, target, notifications.NotificationEventType(row.Event), row.Event, database.JSON{"eventType": row.Event, "notificationId": row.ID}, func(ctx context.Context, p notifications.NotificationProvider, c database.JSON) (bool, error) {
		return notifications.Deliver(ctx, p, c, content)
	})
}
