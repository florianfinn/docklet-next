// Source: docklet-next/issues/853
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 server-side env-write label splice, the Go port of web/src/domain/compose/env-write-label.ts.

package project

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

// editEnvWriteGroup applies each splice to the preceding text and returns the whole
// result or nothing, so services coupled through one variable never half-save.
func editEnvWriteGroup(base []byte, services []string, allow bool) ([]byte, bool) {
	text := string(base)
	for _, service := range services {
		next, ok := editEnvWriteLabel(text, service, allow)
		if !ok {
			return nil, false
		}
		text = next
	}
	return []byte(text), true
}

// editEnvWriteLabel splices one block label line. YAML is parsed for positions only,
// never re-encoded; every ambiguous ownership refuses (false), as the TS version does.
func editEnvWriteLabel(text, service string, allow bool) (string, bool) {
	// Tabs, and line breaks other than LF and CRLF, make parser columns disagree with lines.
	if strings.ContainsAny(text, "\t\u0085\u2028\u2029") || strings.Count(text, "\r") != strings.Count(text, "\r\n") {
		return "", false
	}
	root, ok := envLabelDocument(text)
	if !ok || root.Kind != yaml.MappingNode || root.Style&yaml.FlowStyle != 0 || envLabelField(root, "include") != nil {
		return "", false
	}
	services := envLabelField(root, "services")
	if services == nil || services.Kind != yaml.MappingNode || services.Style&yaml.FlowStyle != 0 || services.Anchor != "" {
		return "", false
	}
	node := envLabelField(services, service)
	if node == nil || node.Kind != yaml.MappingNode || node.Style&yaml.FlowStyle != 0 || envLabelField(node, "extends") != nil || envLabelUnsafe(node) {
		return "", false
	}
	t := newEnvLabelText(text)
	labelsKey, labels := envLabelPair(node, "labels")
	if labels == nil {
		if !allow {
			return text, true
		}
		at, ok := t.offset(node.Content[0])
		if !ok || node.Content[0].Kind != yaml.ScalarNode {
			return "", false
		}
		start, pad := t.lineStart(at), t.indent(at)
		return t.splice(start, start, pad+"labels:"+t.eol+pad+"  "+envWriteLabel+`: "true"`+t.eol), true
	}
	if (labels.Kind != yaml.MappingNode && labels.Kind != yaml.SequenceNode) || labels.Style&yaml.FlowStyle != 0 || len(labels.Content) == 0 {
		return "", false
	}
	keyStart := func() (int, bool) {
		at, ok := t.offset(labelsKey)
		return t.lineStart(at), ok
	}
	if labels.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(labels.Content); i += 2 {
			key, value := labels.Content[i], labels.Content[i+1]
			if key.Kind != yaml.ScalarNode || key.Value != envWriteLabel {
				continue
			}
			keyAt, ok := t.offset(key)
			if !ok || value.Kind != yaml.ScalarNode {
				return "", false
			}
			null := value.ShortTag() == "!!null"
			from, to, ok := t.scalarRange(value)
			if null && value.Value == "" {
				// An empty value has no range of its own; it ends with the key's line.
				from, to, ok = keyAt, keyAt, true
			}
			if !ok {
				return "", false
			}
			if !allow {
				if len(labels.Content) == 2 {
					start, ok := keyStart()
					if !ok {
						return "", false
					}
					return t.splice(start, t.lineEnd(to), ""), true
				}
				return t.splice(t.lineStart(keyAt), t.lineEnd(to), ""), true
			}
			if envLabelTrue(value) {
				return text, true
			}
			// An empty value has no range to replace in place; the snippet covers it.
			if null || from == to {
				return "", false
			}
			return t.splice(from, to, `"true"`), true
		}
	} else {
		for _, item := range labels.Content {
			if item.Kind != yaml.ScalarNode || item.ShortTag() != "!!str" || strings.SplitN(item.Value, "=", 2)[0] != envWriteLabel {
				continue
			}
			from, to, ok := t.scalarRange(item)
			if !ok {
				return "", false
			}
			if !allow {
				start := t.lineStart(from)
				if len(labels.Content) == 1 {
					if start, ok = keyStart(); !ok {
						return "", false
					}
				}
				return t.splice(start, t.lineEnd(to), ""), true
			}
			if item.Value == envWriteLabel+"=true" {
				return text, true
			}
			return t.splice(from, to, envWriteLabel+"=true"), true
		}
	}
	if !allow {
		return text, true
	}
	first := labels.Content[0]
	at, ok := t.offset(first)
	if !ok || first.Kind != yaml.ScalarNode {
		return "", false
	}
	start, pad := t.lineStart(at), t.indent(at)
	if labels.Kind == yaml.SequenceNode {
		return t.splice(start, start, pad+"- "+envWriteLabel+"=true"+t.eol), true
	}
	return t.splice(start, start, pad+envWriteLabel+`: "true"`+t.eol), true
}

// envLabelDocument accepts exactly one valid document whose plain decoding succeeds,
// which also refuses duplicate keys like the TS parser.
func envLabelDocument(text string) (*yaml.Node, bool) {
	decoder := yaml.NewDecoder(strings.NewReader(text))
	var document yaml.Node
	if decoder.Decode(&document) != nil || document.Kind != yaml.DocumentNode || len(document.Content) != 1 {
		return nil, false
	}
	var next yaml.Node
	if err := decoder.Decode(&next); !errors.Is(err, io.EOF) {
		return nil, false
	}
	var plain any
	if yaml.Unmarshal([]byte(text), &plain) != nil {
		return nil, false
	}
	return document.Content[0], true
}

func envLabelPair(node *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if k := node.Content[i]; k.Kind == yaml.ScalarNode && k.Value == key {
			return k, node.Content[i+1]
		}
	}
	return nil, nil
}

func envLabelField(node *yaml.Node, key string) *yaml.Node {
	_, value := envLabelPair(node, key)
	return value
}

// envLabelUnsafe finds anchors, aliases and merge keys anywhere in a service.
func envLabelUnsafe(node *yaml.Node) bool {
	if node.Anchor != "" || node.Kind == yaml.AliasNode {
		return true
	}
	for i, child := range node.Content {
		if node.Kind == yaml.MappingNode && i%2 == 0 && child.Kind == yaml.ScalarNode && child.Value == "<<" {
			return true
		}
		if envLabelUnsafe(child) {
			return true
		}
	}
	return false
}

// envLabelTrue matches the TS predicate: boolean true or the string "true".
func envLabelTrue(value *yaml.Node) bool {
	switch value.ShortTag() {
	case "!!bool":
		return value.Value == "true" || value.Value == "True" || value.Value == "TRUE"
	case "!!str":
		return value.Value == "true"
	}
	return false
}

type envLabelText struct {
	src   string
	lines []int
	bom   int
	eol   string
}

func newEnvLabelText(src string) envLabelText {
	t := envLabelText{src: src, lines: []int{0}, eol: "\n"}
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			t.lines = append(t.lines, i+1)
		}
	}
	if strings.HasPrefix(src, "\ufeff") {
		t.bom = len("\ufeff")
	}
	if strings.Contains(src, "\r\n") {
		t.eol = "\r\n"
	}
	return t
}

// offset converts a parser position (1-based line, 1-based rune column after a BOM) to a byte offset.
func (t envLabelText) offset(n *yaml.Node) (int, bool) {
	line := n.Line - 1
	if line < 0 || line >= len(t.lines) || n.Column < 1 {
		return 0, false
	}
	at := t.lines[line]
	if line == 0 {
		at += t.bom
	}
	for k := 1; k < n.Column; k++ {
		if at >= len(t.src) || t.src[at] == '\n' {
			return 0, false
		}
		_, width := utf8.DecodeRuneInString(t.src[at:])
		at += width
	}
	return at, true
}

func (t envLabelText) lineStart(at int) int { return strings.LastIndexByte(t.src[:at], '\n') + 1 }
func (t envLabelText) lineEnd(at int) int {
	if i := strings.IndexByte(t.src[at:], '\n'); i >= 0 {
		return at + i + 1
	}
	return len(t.src)
}
func (t envLabelText) indent(at int) string {
	line := t.src[t.lineStart(at):at]
	return line[:len(line)-len(strings.TrimLeft(line, " "))]
}
func (t envLabelText) splice(from, to int, value string) string {
	return t.src[:from] + value + t.src[to:]
}

// scalarRange returns the byte range of a scalar written on one line; block scalars,
// tags, anchors and multi-line values refuse.
func (t envLabelText) scalarRange(n *yaml.Node) (int, int, bool) {
	if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle|yaml.TaggedStyle) != 0 || n.Anchor != "" {
		return 0, 0, false
	}
	from, ok := t.offset(n)
	if !ok {
		return 0, 0, false
	}
	line := strings.TrimSuffix(t.src[from:t.lineEnd(from)], "\n")
	line = strings.TrimSuffix(line, "\r")
	switch {
	case n.Style&yaml.DoubleQuotedStyle != 0:
		for i := 1; i < len(line) && line[0] == '"'; i++ {
			if line[i] == '\\' {
				i++
				continue
			}
			if line[i] == '"' {
				return from, from + i + 1, true
			}
		}
		return 0, 0, false
	case n.Style&yaml.SingleQuotedStyle != 0:
		for i := 1; i < len(line) && line[0] == '\''; i++ {
			if line[i] == '\'' {
				if i+1 < len(line) && line[i+1] == '\'' {
					i++
					continue
				}
				return from, from + i + 1, true
			}
		}
		return 0, 0, false
	}
	if k := strings.Index(line, " #"); k >= 0 {
		line = line[:k]
	}
	line = strings.TrimRight(line, " ")
	// A plain value continued on following lines decodes differently from its first line.
	if line != n.Value {
		return 0, 0, false
	}
	return from, from + len(line), true
}

// verifyEnvWriteTree proves that the re-decoded documents differ only in the label
// entry of the named services (and their labels key when it was added or removed),
// and that the result carries the desired state.
func verifyEnvWriteTree(before, after []byte, services []string, allow bool) bool {
	var old, next map[string]any
	if yaml.Unmarshal(before, &old) != nil || yaml.Unmarshal(after, &next) != nil {
		return false
	}
	oldServices, _ := old["services"].(map[string]any)
	nextServices, _ := next["services"].(map[string]any)
	if oldServices == nil || nextServices == nil {
		return false
	}
	for _, name := range services {
		a, _ := oldServices[name].(map[string]any)
		b, _ := nextServices[name].(map[string]any)
		if a == nil || b == nil || envLabelState(b["labels"]) != allow {
			return false
		}
		_, hadLabels := a["labels"]
		_, hasLabels := b["labels"]
		for _, svc := range []map[string]any{a, b} {
			if labels, ok := svc["labels"]; ok {
				svc["labels"] = envLabelStrip(labels)
				// The labels key itself may appear or disappear with its only entry.
				if hadLabels != hasLabels && envLabelEmpty(svc["labels"]) {
					delete(svc, "labels")
				}
			}
		}
	}
	return reflect.DeepEqual(old, next)
}

func envLabelState(labels any) bool {
	switch v := labels.(type) {
	case map[string]any:
		value, ok := v[envWriteLabel]
		return ok && (value == true || value == "true")
	case []any:
		for _, item := range v {
			if item == envWriteLabel+"=true" {
				return true
			}
		}
	}
	return false
}

func envLabelStrip(labels any) any {
	switch v := labels.(type) {
	case map[string]any:
		delete(v, envWriteLabel)
	case []any:
		kept := []any{}
		for _, item := range v {
			if s, ok := item.(string); !ok || strings.SplitN(s, "=", 2)[0] != envWriteLabel {
				kept = append(kept, item)
			}
		}
		return kept
	}
	return labels
}

func envLabelEmpty(labels any) bool {
	switch v := labels.(type) {
	case map[string]any:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}
