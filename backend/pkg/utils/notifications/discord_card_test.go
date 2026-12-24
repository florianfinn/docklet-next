// Source: docklet-next/backend/internal/notification/outbox_text.go
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original Discord card escaping, limit and link tests.

package notifications

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func builtEmbed(t *testing.T, card DiscordCard) discordEmbed {
	t.Helper()
	body, err := buildDiscordCard(DiscordConfig{}, card)
	require.NoError(t, err)
	var payload discordPayload
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Len(t, payload.Embeds, 1)
	return payload.Embeds[0]
}

func TestDiscordCardEscapesMarkdownAndKeepsTheCodeBlockClosed(t *testing.T) {
	embed := builtEmbed(t, DiscordCard{Icon: "🔴", Title: "my_app_1 is unhealthy", Host: "*Example*", Output: "a ``` b"})
	require.Equal(t, `🔴 my\_app\_1 is unhealthy`, embed.Title)
	require.Equal(t, []discordField{{"Host", `\*Example\*`}, {"Last check output", "```\na ''' b\n```"}}, embed.Fields)
}

func TestDiscordCardStaysInsideTheEmbedLimits(t *testing.T) {
	long := strings.Repeat("_", 3000)
	embed := builtEmbed(t, DiscordCard{Icon: "🔴", Title: long, Text: long, Host: long, Output: long})
	require.LessOrEqual(t, len([]rune(embed.Title)), 256)
	total := len([]rune(embed.Title)) + len([]rune(embed.Description))
	for _, field := range embed.Fields {
		require.LessOrEqual(t, len([]rune(field.Value)), 1024)
		total += len([]rune(field.Name)) + len([]rune(field.Value))
	}
	require.LessOrEqual(t, total, 6000)
}

func TestDiscordCardLinksTheTitleOnlyForAcceptedURLs(t *testing.T) {
	for _, link := range []string{"https://docklet.example.com/stacks", "http://192.0.2.10:8080/stacks"} {
		embed := builtEmbed(t, DiscordCard{Title: "x", URL: link})
		require.Equal(t, link, embed.URL)
		require.Empty(t, embed.Description)
	}
	for _, link := range []string{"http://localhost:8080/stacks", "http://hub:8080/stacks", "http://[2001:db8::1]/stacks", "docklet.example.com/stacks"} {
		embed := builtEmbed(t, DiscordCard{Title: "x", URL: link})
		require.Empty(t, embed.URL)
		require.Equal(t, "Open Docklet: "+link, embed.Description)
	}
	require.Empty(t, builtEmbed(t, DiscordCard{Title: "x"}).Description)
}
