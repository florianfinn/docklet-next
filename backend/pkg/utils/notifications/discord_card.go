// Source: docklet-next/backend/internal/notification/outbox_text.go
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original Discord card payload and delivery.

package notifications

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/nicholas-fedor/shoutrrr/pkg/services/chat/discord"
)

// DiscordCard is one notice as a Discord embed. All texts are literal; SendDiscordCard escapes Markdown.
type DiscordCard struct {
	Icon   string
	Title  string
	Text   string
	URL    string
	Color  int
	Host   string
	Output string
	At     time.Time
}

type discordField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type discordEmbed struct {
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	URL         string            `json:"url,omitempty"`
	Color       int               `json:"color"`
	Fields      []discordField    `json:"fields,omitempty"`
	Footer      map[string]string `json:"footer"`
	Timestamp   string            `json:"timestamp"`
}

type discordPayload struct {
	Username  string         `json:"username,omitempty"`
	AvatarURL string         `json:"avatar_url,omitempty"`
	Embeds    []discordEmbed `json:"embeds"`
}

var discordMarkdown = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`)

// clip keeps a value inside Discord's embed limits; an oversized one rejects the whole message.
func clip(value string, limit int) string {
	if runes := []rune(value); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return value
}

// discordTitleURL reports whether Discord surely accepts the link as an embed URL. It rejects the whole
// message for a malformed one, so single-label hosts and IPv6 literals go into the text instead.
func discordTitleURL(link string) bool {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := u.Hostname()
	return strings.Contains(strings.Trim(host, "."), ".") && (net.ParseIP(host) == nil || net.ParseIP(host).To4() != nil)
}

func buildDiscordCard(config DiscordConfig, card DiscordCard) ([]byte, error) {
	embed := discordEmbed{
		Title:       clip(card.Icon+" "+discordMarkdown.Replace(card.Title), 256),
		Description: clip(discordMarkdown.Replace(card.Text), 2000),
		Color:       card.Color,
		Footer:      map[string]string{"text": "Docklet"},
		Timestamp:   card.At.UTC().Format(time.RFC3339),
	}
	if discordTitleURL(card.URL) {
		embed.URL = card.URL
	} else if card.URL != "" {
		embed.Description = strings.TrimPrefix(embed.Description+"\nOpen Docklet: "+card.URL, "\n")
	}
	if card.Host != "" {
		embed.Fields = append(embed.Fields, discordField{"Host", clip(discordMarkdown.Replace(card.Host), 1024)})
	}
	if card.Output != "" {
		// A backtick run in the output must not close the code block.
		output := strings.ReplaceAll(card.Output, "`", "'")
		embed.Fields = append(embed.Fields, discordField{"Last check output", "```\n" + clip(output, 1000) + "\n```"})
	}
	return json.Marshal(discordPayload{Username: config.Username, AvatarURL: config.AvatarURL, Embeds: []discordEmbed{embed}})
}

// SendDiscordCard sends one card through Shoutrrr's raw JSON mode.
func SendDiscordCard(config DiscordConfig, card DiscordCard) error {
	payload, err := buildDiscordCard(config, card)
	if err != nil {
		return fmt.Errorf("failed to build Discord card: %w", err)
	}
	target := &discord.Config{WebhookID: config.WebhookID, Token: config.Token, JSON: true}
	return sendShoutrrrInternal("Discord", target.GetURL().String(), string(payload), nil)
}
