package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// holes asks the network, so its answer can change without a change here.
func holes() error {
	err := errors.Join(
		goTool("govulncheck", "./...")("."),
		command("web", "npm", "audit", "--audit-level=high")("."),
		checkDartHoles("."),
		checkLicences("."),
	)
	if err == nil {
		fmt.Println("No known holes, and every licence is allowed.")
	}
	return err
}

type dartPackage struct {
	Package struct {
		Ecosystem string `json:"ecosystem"`
		Name      string `json:"name"`
	} `json:"package"`
	Version string `json:"version"`
}

// checkDartHoles asks osv.dev, because Dart has no command for it. Only names and versions of public packages are sent.
func checkDartHoles(root string) error {
	lock, err := os.ReadFile(filepath.Join(root, "app/pubspec.lock"))
	if err != nil {
		return err
	}
	packages := dartPackages(string(lock))
	if len(packages) == 0 {
		return errors.New("app/pubspec.lock names no packages")
	}
	return askOSV(packages)
}

var lockEntry = regexp.MustCompile(`(?m)^  (\w+):\r?\n(?:    .*\n)*?    source: hosted\r?\n    version: "([^"]+)"`)

func dartPackages(lock string) []dartPackage {
	var packages []dartPackage
	for _, entry := range lockEntry.FindAllStringSubmatch(lock, -1) {
		p := dartPackage{Version: entry[2]}
		p.Package.Ecosystem, p.Package.Name = "Pub", entry[1]
		packages = append(packages, p)
	}
	return packages
}

func askOSV(packages []dartPackage) error {
	question, err := json.Marshal(map[string]any{"queries": packages})
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 30 * time.Second}
	response, err := client.Post("https://api.osv.dev/v1/querybatch", "application/json", bytes.NewReader(question))
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var answer struct {
		Results []struct{ Vulns []struct{ ID string } }
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("osv.dev answered %s", response.Status)
	}
	if err := json.NewDecoder(response.Body).Decode(&answer); err != nil {
		return err
	}
	if len(answer.Results) != len(packages) {
		return fmt.Errorf("osv.dev answered for %d of %d Dart packages", len(answer.Results), len(packages))
	}
	var faults []error
	for i, result := range answer.Results {
		for _, hole := range result.Vulns {
			faults = append(faults, fmt.Errorf("%s %s has a known hole: https://osv.dev/%s", packages[i].Package.Name, packages[i].Version, hole.ID))
		}
	}
	return errors.Join(faults...)
}
