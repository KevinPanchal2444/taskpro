package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"
)

// ourImage is what `docker build -f deploy/Dockerfile -t taskpro:dev .` makes.
const ourImage = "taskpro:dev"

// images looks for known holes in what the systems inside our image and that of PostgreSQL bring along. A hole counts when
// there is something to do about it: a repaired package for our image, a newer image for PostgreSQL.
func images() error {
	compose, err := os.ReadFile(filepath.FromSlash("server/internal/app/compose.yaml"))
	if err != nil {
		return err
	}
	fixed := regexp.MustCompile(`postgres:(\d+)\.\d+@sha256:\w+`).FindStringSubmatch(string(compose))
	if fixed == nil {
		return errors.New("compose.yaml names no fixed image of PostgreSQL")
	}
	newest := "postgres:" + fixed[1]
	if _, err := output(".", "docker", "pull", "--quiet", newest); err != nil {
		return err
	}
	ours, err := holesInImage(ourImage)
	if err != nil {
		return err
	}
	theirs, err := holesInImage(fixed[0])
	if err != nil {
		return err
	}
	left, err := holesInImage(newest)
	if err != nil {
		return err
	}
	var faults []error
	for _, h := range ours {
		faults = append(faults, fmt.Errorf("our image: %w", h))
	}
	for _, h := range theirs {
		if !slices.ContainsFunc(left, func(l hole) bool { return l.Package == h.Package && l.id == h.id }) {
			faults = append(faults, fmt.Errorf("the image of PostgreSQL in compose.yaml, closed in the newest one: %w", h))
		}
	}
	// The packages of PostgreSQL itself come from the project and not from Debian, so osv.dev does not know them.
	version := func(image string) (string, error) {
		return output(".", "docker", "run", "--rm", "--entrypoint", "postgres", image, "--version")
	}
	have, err := version(fixed[0])
	if err != nil {
		return err
	}
	if there, err := version(newest); err != nil || there != have {
		faults = append(faults, err, fmt.Errorf("compose.yaml has %s, and there is %s: read its notes for closed holes and take it", have, there))
	}
	if err := errors.Join(faults...); err != nil {
		return err
	}
	fmt.Printf("No hole in the images that an update would close. %d wait for a repair by Debian.\n", len(left))
	return nil
}

// holesInImage finds the holes for which there is a repaired package.
func holesInImage(image string) ([]hole, error) {
	said, err := output(".", "docker", "run", "--rm", "--entrypoint", "sh", image, "-c",
		`cat /etc/os-release && echo && if test -f /lib/apk/db/installed; then cat /lib/apk/db/installed; else dpkg-query -W -f '${source:Package} ${source:Version}\n'; fi`)
	if err != nil {
		return nil, err
	}
	packages, err := systemPackages(said)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", image, err)
	}
	found, err := askOSV(packages)
	if err != nil {
		return nil, err
	}
	closed := make([]bool, len(found))
	var asking errgroup.Group
	asking.SetLimit(10)
	for i, h := range found {
		asking.Go(func() error {
			var about advisory
			if err := osv("GET", "vulns/"+h.id, nil, &about); err != nil {
				return err
			}
			closed[i] = about.isClosed(h.osvPackage)
			return nil
		})
	}
	if err := asking.Wait(); err != nil {
		return nil, err
	}
	var left []hole
	for i, h := range found {
		if closed[i] {
			left = append(left, h)
		}
	}
	return left, nil
}

// advisory is what osv.dev says about a hole.
type advisory struct {
	Affected []struct {
		Package struct{ Ecosystem, Name string }
		Ranges  []struct{ Events []struct{ Fixed string } }
	}
}

// isClosed tells whether a later version of this package does not have the hole.
func (a advisory) isClosed(p osvPackage) bool {
	for _, one := range a.Affected {
		if one.Package.Ecosystem != p.Package.Ecosystem || one.Package.Name != p.Package.Name {
			continue
		}
		for _, r := range one.Ranges {
			for _, e := range r.Events {
				if e.Fixed != "" {
					return true
				}
			}
		}
	}
	return false
}

var release = regexp.MustCompile(`(?m)^(ID|VERSION_ID)="?([\w.]+)"?$`)

// systemPackages reads the file os-release, and after an empty line what apk or dpkg say is installed. Holes are listed by the
// name of the source from which a package is made.
func systemPackages(said string) ([]osvPackage, error) {
	about, installed, _ := strings.Cut(strings.ReplaceAll(said, "\r", ""), "\n\n")
	facts := map[string]string{}
	for _, m := range release.FindAllStringSubmatch(about, -1) {
		facts[m[1]] = m[2]
	}
	var packages []osvPackage
	add := func(ecosystem, name, version string) {
		p := osvPackage{Version: version}
		p.Package.Ecosystem, p.Package.Name = ecosystem, name
		if name != "" && version != "" && !slices.Contains(packages, p) {
			packages = append(packages, p)
		}
	}
	switch facts["ID"] {
	case "alpine":
		parts := append(strings.Split(facts["VERSION_ID"], "."), "")
		for entry := range strings.SplitSeq(installed, "\n\n") {
			fields := map[string]string{}
			for line := range strings.SplitSeq(entry, "\n") {
				name, value, _ := strings.Cut(line, ":")
				fields[name] = value
			}
			add("Alpine:v"+parts[0]+"."+parts[1], fields["o"], fields["V"])
		}
	case "debian":
		for line := range strings.SplitSeq(installed, "\n") {
			name, version, _ := strings.Cut(line, " ")
			add("Debian:"+facts["VERSION_ID"], name, version)
		}
	}
	if len(packages) == 0 {
		return nil, fmt.Errorf("no packages of the system %q %q are listed", facts["ID"], facts["VERSION_ID"])
	}
	return packages, nil
}
