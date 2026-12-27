// Source: docklet-next/issues/308
// Revision: 8696c990fba68be0dd3ca9ac4de61434f6c56131
// Retrieved: 2026-11-06
// License: Apache-2.0
// Deviations: Original readable outbox notice templates; M21 container update failure subject and link; M24 scheduled recovery notices; #901 healthcheck output and recovery notice; Discord card facts beside the text.

package notification

import (
	"fmt"
	"strings"

	"github.com/florianfinn/docklet-next/backend/internal/database"
)

// reasonPhrases turns typed outbox reasons into short English phrases; codes stay in the webhook variables.
var reasonPhrases = map[string]string{
	"restore.unavailable":                     "the previous version is unavailable",
	"restore.files-changed":                   "the saved configuration changed",
	"restore.shared-reference":                "the image reference is shared",
	"runtime.volume-busy":                     "a restore or backup is using a volume of the target",
	"image.busy":                              "another image operation is running",
	"container.auto-remove":                   "--rm",
	"runtime.failed":                          "the deployment failed",
	"runtime.interrupted":                     "the run was interrupted",
	"backup.failed":                           "the backup failed",
	"volume.backup.interrupted":               "the run was interrupted",
	"volume.restore.interrupted":              "the run was interrupted",
	"volume.restore.interrupted-before-write": "the run was interrupted before any data was written",
	"volume.backup.restart-failed":            "containers could not be restarted afterwards",
	"volume.backup.source-unreadable":         "some files could not be read; the snapshot lacks them",
	"volume.restore.restart-failed":           "containers could not be restarted afterwards",
	"volume.backup.repository-unavailable":    "the backup repository is unavailable",
	"volume.backup.repository-check-failed":   "the backup repository check failed",
	"volume.backup.engine-unavailable":        "the backup engine is unavailable",
	"volume.backup.engine-timeout":            "the backup engine timed out",
	"volume.backup.engine-output-invalid":     "the backup engine returned an invalid result",
	"volume.backup.snapshot-not-found":        "the snapshot was not found",
	"volume.backup.writer-unconfirmed":        "writing containers could not be paused safely",
	"volume.restore.failed-partial":           "the restore completed only partially",
	"volume.restore.safety-failed":            "the safety backup before the restore failed",
	"volume.restore.safety-incomplete":        "the safety backup could not read every file; nothing was changed",
	"volume.helper-unavailable":               "the helper container is unavailable",
	"backup.target.unreachable":               "the backup target is unreachable",
	"backup.target.not-mounted":               "the backup target is not mounted",
	"backup.target.mount-failed":              "the backup target could not be mounted",
	"backup.target.path-missing":              "the backup target path is missing",
	"backup.target.permission-denied":         "the backup target denied access",
	"backup.copy.insufficient-space":          "there is not enough space on the backup target",
	"backup.copy.mount-failed":                "the backup target could not be mounted for the copy",
	"backup.copy.write-failed":                "the copy to the backup target failed",
}

const unknownReasonPhrase = "an unexpected error occurred"

var operationTitles = map[string]string{"deploy-project": "Deployment", "redeploy-project": "Redeploy", "update-project": "Update", "restore-project": "Restore", "update-container": "Update", "restore-container-image": "Restore"}

// outboxLinkPaths point notices to the web page that lists the affected resource.
var outboxLinkPaths = map[string]string{"deploy_failed": "/stacks", "backup_failed": "/backups", "host_offline": "/hosts", "auto_heal": "/containers", "sustained_load": "/dashboard", "container_unhealthy": "/containers"}

func reasonPhrase(code string) string {
	if phrase, ok := reasonPhrases[code]; ok {
		return phrase
	}
	return unknownReasonPhrase
}

// outboxNotice holds one outbox event for both renderings: the plain text and the Discord card.
type outboxNotice struct {
	// lines are the text without the link; the first one is the title and email subject.
	lines []string
	// headline is the card title; the host is a field of its own there.
	headline string
	level    noticeLevel
	// summary replaces the text details on the card when the title line carries them.
	summary string
	output  string
}

// outboxText is the plain message of one outbox event; its first line is the title and email subject.
func outboxText(eventType, host string, payload database.JSON, linkBase string) string {
	notice := buildOutboxNotice(eventType, host, payload)
	lines := notice.lines
	if notice.output != "" {
		lines = append(lines, "Last check output: "+notice.output)
	}
	if linkBase != "" {
		lines = append(lines, "Open Docklet: "+linkBase+outboxListPath(eventType, payload))
	}
	return strings.Join(lines, "\n")
}

func outboxListPath(eventType string, payload database.JSON) string {
	if container, _ := payload["container"].(string); eventType == "deploy_failed" && container != "" {
		return "/containers"
	}
	return outboxLinkPaths[eventType]
}

func buildOutboxNotice(eventType, host string, payload database.JSON) outboxNotice {
	str := func(key string) string { v, _ := payload[key].(string); return v }
	num := func(key string) float64 {
		switch v := payload[key].(type) {
		case float64:
			return v
		case int:
			return float64(v)
		case int64:
			return float64(v)
		}
		return 0
	}
	lines := []string{}
	headline, level, summary, output := "", levelError, "", ""
	switch eventType {
	case "deploy_failed":
		title := operationTitles[str("operation")]
		if title == "" {
			title = "Deployment"
		}
		name := str("stack")
		subject := "stack " + name
		if container := str("container"); container != "" {
			name = container
			subject = "container " + container
		}
		if scheduled, _ := payload["scheduled"].(bool); scheduled {
			// Short first line for the subject; details follow in the body.
			head, detail := "Scheduled update failed", "Reason: "+reasonPhrase(str("reason"))
			switch str("reason") {
			case "auto-restored":
				detail = "The previous version is running again."
			case "auto-restore-failed":
				detail = "The automatic restore failed too — action needed."
			case "auto-restore-unavailable":
				detail = fmt.Sprintf("An automatic restore was not possible (%s) — action needed.", reasonPhrase(str("recoveryReason")))
			case "update-interrupted":
				head, detail = "Scheduled update interrupted", "Check the target."
			}
			headline = head + ": " + name
			lines = append(lines, fmt.Sprintf("%s: %s on %s", head, subject, host), detail)
			// A not-needed recovery proved no workload effect worth restoring.
			switch str("recovery") {
			case "restored", "restore-failed", "unavailable", "interrupted":
				lines = append(lines, "Volume data was not restored; the app may already have migrated it.")
			}
		} else {
			headline = title + " failed: " + name
			lines = append(lines, fmt.Sprintf("%s failed: %s on %s", title, subject, host), "Reason: "+reasonPhrase(str("reason")))
		}
	case "backup_failed":
		title := "Backup"
		if str("operation") == "restore" {
			title = "Restore"
		}
		headline = title + " failed: " + str("volume")
		lines = append(lines, fmt.Sprintf("%s failed: volume %s on %s", title, str("volume"), host), "Reason: "+reasonPhrase(str("reason")))
	case "host_offline":
		if str("outcome") == "online" {
			headline, level = host+" is back online", levelOK
			lines = append(lines, fmt.Sprintf("Host %s is back online", host))
		} else {
			headline = host + " is offline"
			lines = append(lines, fmt.Sprintf("Host %s is offline", host))
		}
	case "auto_heal":
		container := str("container")
		switch str("outcome") {
		case "restarted":
			headline, level = "Auto Heal restarted "+container, levelWarning
			lines = append(lines, fmt.Sprintf("Auto Heal restarted %s on %s", container, host))
		case "restart-failed":
			headline = "Auto Heal could not restart " + container
			lines = append(lines, fmt.Sprintf("Auto Heal could not restart %s on %s", container, host))
		case "limit-reached":
			headline = "Auto Heal restart limit reached: " + container
			lines = append(lines, fmt.Sprintf("Auto Heal restart limit reached for %s on %s", container, host), fmt.Sprintf("%.0f restarts in %.0f min; healing is paused for this container", num("restarts"), num("windowMinutes")))
		default:
			headline, level = "Auto Heal checked "+container, levelWarning
			lines = append(lines, fmt.Sprintf("Auto Heal checked %s on %s", container, host))
		}
	case "sustained_load":
		metric := map[string]string{"cpu": "CPU", "memory": "memory"}[str("metric")]
		if metric == "" {
			metric = "resource"
		}
		subject, name := host, host
		if container := str("container"); container != "" {
			subject, name = container+" on "+host, container
		}
		headline, level = fmt.Sprintf("High %s load: %s", metric, name), levelWarning
		summary = fmt.Sprintf("%.0f%% for %.0f min (threshold %.0f%%)", num("percent"), num("minutes"), num("threshold"))
		lines = append(lines, fmt.Sprintf("High %s load on %s: %.0f%% above %.0f%% for %.0f min", metric, subject, num("percent"), num("threshold"), num("minutes")))
	case "container_unhealthy":
		container := str("container")
		switch {
		case str("outcome") == "recovered" && str("reason") == "restart-loop":
			headline, level = container+" is running again", levelOK
			lines = append(lines, fmt.Sprintf("Container %s on %s is running again", container, host), fmt.Sprintf("Restarting stopped after %.0f min", num("minutes")))
		case str("outcome") == "recovered":
			headline, level = container+" is healthy again", levelOK
			lines = append(lines, fmt.Sprintf("Container %s on %s is healthy again", container, host), fmt.Sprintf("Healthcheck passing again after %.0f min", num("minutes")))
		case str("reason") == "restart-loop":
			headline = container + " keeps restarting"
			lines = append(lines, fmt.Sprintf("Container %s on %s keeps restarting", container, host), fmt.Sprintf("%.0f restarts in 10 min", num("restarts")))
		default:
			headline = container + " is unhealthy"
			lines = append(lines, fmt.Sprintf("Container %s on %s is unhealthy", container, host), fmt.Sprintf("Healthcheck failing for %.0f min", num("minutes")))
			output = str("output")
		}
	default:
		headline, level = "Docklet notice", levelWarning
		lines = append(lines, fmt.Sprintf("Docklet notice on %s", host))
	}
	return outboxNotice{lines: lines, headline: headline, level: level, summary: summary, output: output}
}
