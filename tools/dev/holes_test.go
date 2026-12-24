package main

import "testing"

func TestDartPackages(t *testing.T) {
	got := dartPackages(`packages:
  flutter:
    dependency: "direct main"
    description: flutter
    source: sdk
    version: "0.0.0"
  http:
    dependency: "direct main"
    description:
      name: http
      url: "https://pub.dev"
    source: hosted
    version: "1.5.0"
  path:
    dependency: transitive
    description:
      name: path
    source: hosted
    version: "1.9.1"
sdks:
  dart: ">=3.9.0 <4.0.0"
`)
	if len(got) != 2 || got[0].Package.Name != "http" || got[0].Version != "1.5.0" || got[1].Package.Name != "path" || got[1].Version != "1.9.1" {
		t.Errorf("got %+v", got)
	}
}
