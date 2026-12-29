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

// osvPackage is a package as osv.dev calls it. Only names and versions of public packages are sent there.
type osvPackage struct {
	Package struct {
		Ecosystem string `json:"ecosystem"`
		Name      string `json:"name"`
	} `json:"package"`
	Version string `json:"version"`
}

// checkDartHoles asks osv.dev, because Dart has no command for it.
func checkDartHoles(root string) error {
	lock, err := os.ReadFile(filepath.Join(root, "app/pubspec.lock"))
	if err != nil {
		return err
	}
	packages := dartPackages(string(lock))
	if len(packages) == 0 {
		return errors.New("app/pubspec.lock names no packages")
	}
	found, err := askOSV(packages)
	for _, h := range found {
		err = errors.Join(err, h)
	}
	return err
}

var lockEntry = regexp.MustCompile(`(?m)^  (\w+):\r?\n(?:    .*\n)*?    source: hosted\r?\n    version: "([^"]+)"`)

func dartPackages(lock string) []osvPackage {
	var packages []osvPackage
	for _, entry := range lockEntry.FindAllStringSubmatch(lock, -1) {
		p := osvPackage{Version: entry[2]}
		p.Package.Ecosystem, p.Package.Name = "Pub", entry[1]
		packages = append(packages, p)
	}
	return packages
}

// hole is a known one in a package that we have.
type hole struct {
	osvPackage
	id string
}

func (h hole) Error() string {
	return fmt.Sprintf("%s %s has a known hole: https://osv.dev/%s", h.Package.Name, h.Version, h.id)
}

func askOSV(packages []osvPackage) (found []hole, err error) {
	question, err := json.Marshal(map[string]any{"queries": packages})
	if err != nil {
		return nil, err
	}
	var answer struct {
		Results []struct {
			Vulns []struct{ ID string }
			More  string `json:"next_page_token"`
		}
	}
	if err := osv(http.MethodPost, "querybatch", question, &answer); err != nil {
		return nil, err
	}
	if len(answer.Results) != len(packages) {
		return nil, fmt.Errorf("osv.dev answered for %d of %d packages", len(answer.Results), len(packages))
	}
	for i, result := range answer.Results {
		if result.More != "" {
			return nil, fmt.Errorf("osv.dev has more holes of %s than fit into an answer", packages[i].Package.Name)
		}
		for _, v := range result.Vulns {
			found = append(found, hole{packages[i], v.ID})
		}
	}
	return found, nil
}

func osv(method, path string, question []byte, answer any) error {
	request, err := http.NewRequest(method, "https://api.osv.dev/v1/"+path, bytes.NewReader(question))
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 30 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("osv.dev answered %s", response.Status)
	}
	return json.NewDecoder(response.Body).Decode(answer)
}
