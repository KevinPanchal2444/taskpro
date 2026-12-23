// Package access knows what each role may do.
package access

import (
	_ "embed"
	"encoding/json"
)

//go:embed permissions.json
var source []byte

// Roles lists the permissions of the fixed roles.
type Roles struct {
	Workspace map[string][]string `json:"workspace"`
	// WorkspaceIfAllowed holds what a workspace can switch on for a role.
	WorkspaceIfAllowed map[string][]string `json:"workspace_if_allowed"`
	Project            map[string][]string `json:"project"`
}

// Fixed returns the fixed roles from permissions.json.
func Fixed() Roles {
	var r Roles
	if err := json.Unmarshal(source, &r); err != nil {
		panic(err) // the file is part of the program
	}
	return r
}
