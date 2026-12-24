package main

import (
	"errors"
	"fmt"
)

// holes asks the network, so its answer can change without a change here.
func holes() error {
	err := errors.Join(
		goTool("govulncheck", "./...")("."),
		command("web", "npm", "audit", "--audit-level=high")("."),
		checkLicences("."),
	)
	if err == nil {
		fmt.Println("No known holes, and every licence is allowed.")
	}
	return err
}
