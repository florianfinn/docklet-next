// Source: docklet-next/backend/internal/notification/outbox_text.go
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original Discord card for outbox notices.

package notification

import (
	"net/url"
	"strings"

	"github.com/florianfinn/docklet-next/backend/internal/notification/notificationoutbox"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/notifications"
)

type noticeLevel struct {
	icon  string
	color int
}

var (
	levelError   = noticeLevel{"🔴", 0xED4245}
	levelWarning = noticeLevel{"🟠", 0xFAA61A}
	levelOK      = noticeLevel{"🟢", 0x3BA55D}
)

// outboxCard renders the same facts as outboxText with the affected resource as the linked title.
func outboxCard(row notificationoutbox.Row, host, linkBase string) *notifications.DiscordCard {
	notice := buildOutboxNotice(row.Event, host, row.Payload)
	text := notice.summary
	if text == "" {
		text = strings.Join(notice.lines[1:], "\n")
		if reason, ok := strings.CutPrefix(text, "Reason: "); ok {
			text = strings.ToUpper(reason[:1]) + reason[1:]
		}
	}
	// Notices about the host itself name it in the title.
	if container, _ := row.Payload["container"].(string); row.Event == "host_offline" || row.Event == "sustained_load" && container == "" {
		host = ""
	}
	card := &notifications.DiscordCard{Icon: notice.level.icon, Color: notice.level.color, Title: notice.headline, Text: text, Host: host, Output: notice.output, At: row.CreatedAt}
	if linkBase != "" {
		card.URL = linkBase + outboxCardPath(row)
	}
	return card
}

// outboxCardPath opens the affected container or stack, else the list page. Container pages resolve
// "<host>~<name>", which survives a recreate; stack pages need the ID, absent in rows of older versions.
func outboxCardPath(row notificationoutbox.Row) string {
	if name, _ := row.Payload["container"].(string); name != "" {
		return "/containers/" + url.PathEscape(row.EnvironmentID+"~"+name)
	}
	if id, _ := row.Payload["stackId"].(string); id != "" {
		return "/stacks/" + url.PathEscape(row.EnvironmentID+"~"+id)
	}
	return outboxListPath(row.Event, row.Payload)
}
