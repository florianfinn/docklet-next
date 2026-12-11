// Source: docklet-next/issues/840
// Revision: b63a1241bbfbfbbe61c22bef2b959a78efe2667e
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original Compose image interpolation tokenizer and binding source classification.

package project

import (
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"strings"
)

type imageSubstitution struct {
	start, end         int
	variable, operator string
}

func variableStart(c byte) bool { return c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }
func variablePart(c byte) bool  { return variableStart(c) || c >= '0' && c <= '9' }

// Occurrences retain boundaries: two uses of the same name are still two substitutions.
func imageSubstitutions(source string) (out []imageSubstitution, valid bool) {
	valid = true
	for i := 0; i < len(source); i++ {
		if source[i] != '$' {
			continue
		}
		start := i
		if i+1 < len(source) && source[i+1] == '$' {
			i++
			continue
		}
		i++
		braced := i < len(source) && source[i] == '{'
		if braced {
			i++
		}
		name := i
		if i >= len(source) || !variableStart(source[i]) {
			valid = false
			i--
			continue
		}
		for i < len(source) && variablePart(source[i]) {
			i++
		}
		token := imageSubstitution{start: start, variable: source[name:i]}
		if braced {
			opStart := i
			if i < len(source) && source[i] == ':' {
				i++
			}
			if i < len(source) && strings.ContainsRune("-?+", rune(source[i])) {
				i++
				token.operator = source[opStart:i]
				for i < len(source) && source[i] != '}' {
					if source[i] == '$' || source[i] == '{' {
						valid = false
					}
					i++
				}
			}
			if i >= len(source) || source[i] != '}' {
				valid = false
			} else {
				i++
			}
		}
		token.end = i
		out = append(out, token)
		i--
	}
	return
}

// Drift uses every interpolation, independently of whether it is safely rewritable.
func imageUsesInterpolation(source string) bool {
	tokens, _ := imageSubstitutions(source)
	return len(tokens) > 0
}

func classifyImageVariable(source string) (shape, variable string, ok bool) {
	tokens, valid := imageSubstitutions(source)
	if !valid || len(tokens) != 1 || strings.Contains(source, "@") || strings.Contains(source, "$$") {
		return "", "", false
	}
	token := tokens[0]
	if len(token.variable) > 128 || token.operator == "+" || token.operator == ":+" || token.end != len(source) {
		return "", "", false
	}
	if token.start == 0 {
		return "whole", token.variable, true
	}
	prefix := source[:token.start]
	if strings.HasSuffix(prefix, ":") && len(prefix) > 1 && !strings.Contains(prefix, "$") {
		return "tag", token.variable, true
	}
	return "", "", false
}

type interpolationSource struct {
	Path, State string
	External    bool
}

// State distinguishes an explicit empty input from a selected default or an unset variable.
// The expression is required because :- and - select defaults under different conditions.
func effectiveInterpolationSource(snapshot *life.Snapshot, source, variable string) interpolationSource {
	value, set := snapshot.Model.Environment[variable]
	tokens, _ := imageSubstitutions(source)
	for _, token := range tokens {
		if token.variable != variable {
			continue
		}
		if token.operator == ":-" && (!set || value == "") || token.operator == "-" && !set {
			return interpolationSource{State: "default"}
		}
	}
	if !set {
		return interpolationSource{State: "unset"}
	}
	path, external := projects.InterpolationSource(snapshot.Model, variable)
	state := "assigned"
	if value == "" {
		state = "empty"
	}
	return interpolationSource{Path: path, State: state, External: external}
}
