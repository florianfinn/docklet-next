// Source: docklet-next/issues/853
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 env-write label splice proofs over the shared Go and web corpus.

package project

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type envLabelCase struct {
	Name     string   `json:"name"`
	Services []string `json:"services"`
	Allow    bool     `json:"allow"`
	Input    string   `json:"input"`
	Output   *string  `json:"output"`
}

func envLabelCorpus(t *testing.T) []envLabelCase {
	t.Helper()
	body, err := os.ReadFile("../../../types/updater/testdata/env-write-label/corpus.json")
	require.NoError(t, err)
	var cases []envLabelCase
	require.NoError(t, json.Unmarshal(body, &cases))
	require.GreaterOrEqual(t, len(cases), 30)
	return cases
}

// envLabelChangedLines returns the whole lines that differ between a and b; a splice
// that touches bytes inside an unchanged line fails because the region is not line-aligned.
func envLabelChangedLines(t *testing.T, a, b string) (removed, added []string) {
	t.Helper()
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	prefix = strings.LastIndexByte(a[:prefix], '\n') + 1
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	// Align the common suffix to a line start in both texts.
	for suffix > 0 && !(a[len(a)-suffix-1] == '\n' && b[len(b)-suffix-1] == '\n') {
		suffix--
	}
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.SplitAfter(strings.TrimSuffix(s, "\n"), "\n")
	}
	return split(a[prefix : len(a)-suffix]), split(b[prefix : len(b)-suffix])
}

// B6.3–B6.7, B6.9: the Go splice agrees with the TS splice on verdict and bytes.
func TestEnvWriteLabelCorpus(t *testing.T) {
	for _, c := range envLabelCorpus(t) {
		t.Run(c.Name, func(t *testing.T) {
			got, ok := editEnvWriteGroup([]byte(c.Input), c.Services, c.Allow)
			if c.Output == nil {
				require.False(t, ok, "Go edits a layout the TS splice refuses")
				return
			}
			require.True(t, ok, "Go refuses a layout the TS splice edits")
			require.Equal(t, *c.Output, string(got))
			if *c.Output == c.Input {
				return
			}
			require.True(t, verifyEnvWriteTree([]byte(c.Input), got, c.Services, c.Allow))
			if len(c.Services) > 1 {
				return
			}
			removed, added := envLabelChangedLines(t, c.Input, string(got))
			require.LessOrEqual(t, len(removed)+len(added), 2, "only label lines change: -%q +%q", removed, added)
			for _, line := range append(removed, added...) {
				require.True(t, strings.Contains(line, envWriteLabel) || strings.TrimSpace(line) == "labels:", "unexpected changed line %q", line)
			}
		})
	}
}

// B6.6: CRLF, BOM and a missing trailing newline survive outside the spliced line.
func TestEnvWriteLabelKeepsLineEndings(t *testing.T) {
	for _, c := range envLabelCorpus(t) {
		if !strings.HasPrefix(c.Name, "bytes:") || c.Output == nil {
			continue
		}
		got, ok := editEnvWriteGroup([]byte(c.Input), c.Services, c.Allow)
		require.True(t, ok, c.Name)
		require.Equal(t, strings.HasPrefix(c.Input, "\ufeff"), strings.HasPrefix(string(got), "\ufeff"), c.Name)
		require.Equal(t, strings.Contains(c.Input, "\r\n"), strings.Contains(string(got), "\r\n"), c.Name)
		if strings.Contains(c.Input, "\r\n") {
			require.Equal(t, strings.Count(string(got), "\n"), strings.Count(string(got), "\r\n"), c.Name)
		}
	}
}

func TestEnvWriteLabelTreeVerification(t *testing.T) {
	before := []byte("services:\n  app:\n    image: app:1\n  worker:\n    image: app:1\n    labels:\n      example: keep\n")
	good := []byte("services:\n  app:\n    labels:\n      " + envWriteLabel + ": \"true\"\n    image: app:1\n  worker:\n    image: app:1\n    labels:\n      example: keep\n")
	require.True(t, verifyEnvWriteTree(before, good, []string{"app"}, true))
	require.False(t, verifyEnvWriteTree(before, good, []string{"app"}, false), "the desired state must be present")
	for name, after := range map[string]string{
		"extra key":           strings.Replace(string(good), "    image: app:1\n  worker", "    image: app:1\n    restart: always\n  worker", 1),
		"other service label": strings.Replace(string(good), "example: keep", "example: changed", 1),
		"other label":         strings.Replace(string(good), "\"true\"\n", "\"true\"\n      extra: x\n", 1),
		"image":               strings.Replace(string(good), "app:1\n  worker", "app:2\n  worker", 1),
	} {
		require.False(t, verifyEnvWriteTree(before, []byte(after), []string{"app"}, true), name)
	}
}
