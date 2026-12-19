// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 detail naming the lifecycle input Docklet could not read.

package image

// UnreadableContractVersion is the first hub contract that decodes Problem.Unreadable.
const UnreadableContractVersion = 35

// Unreadable names the input an update.snapshot-unavailable refusal could not read.
// recorded-input is an env file of the stack (a recorded --env-file or an env_file
// inside the stack). File is stack-relative (beside-stack files: relative to the
// projects directory).
type Unreadable struct {
	Kind string `json:"kind" enum:"projects-directory,beside-stack,recorded-input"`
	File string `json:"file,omitzero" maxLength:"255"`
}

// SafeUnreadable keeps the detail only for update.snapshot-unavailable with a
// known kind; a file that is not a safe relative path is dropped.
func SafeUnreadable(code string, value *Unreadable) *Unreadable {
	if code != "update.snapshot-unavailable" || value == nil {
		return nil
	}
	switch value.Kind {
	case "projects-directory", "beside-stack", "recorded-input":
	default:
		return nil
	}
	copy := Unreadable{Kind: value.Kind}
	if value.Kind != "projects-directory" && SafeRuntimeFile(value.File) {
		copy.File = value.File
	}
	return &copy
}
