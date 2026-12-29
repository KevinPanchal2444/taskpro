package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestSystemPackages(t *testing.T) {
	for _, c := range []struct{ said, want string }{
		{"NAME=\"Alpine Linux\"\nID=alpine\nVERSION_ID=3.25.1\n\nC:Q1x=\nP:libssl3\nV:3.5.1-r0\no:openssl\n\nP:libcrypto3\nV:3.5.1-r0\no:openssl\n\nP:musl\nV:1.2.6-r1\no:musl\nF:lib\n",
			"[Alpine:v3.25 openssl 3.5.1-r0] [Alpine:v3.25 musl 1.2.6-r1]"},
		{"PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nVERSION_ID=\"13\"\nID=debian\n\nopenssl 3.5.1-1\nglibc 2.41-12\nglibc 2.41-12", "[Debian:13 openssl 3.5.1-1] [Debian:13 glibc 2.41-12]"},
		{"ID=other\nVERSION_ID=1\n\nopenssl 3", `no packages of the system "other" "1" are listed`},
		{"ID=debian\nVERSION_ID=\"13\"\n\n", `no packages of the system "debian" "13" are listed`},
	} {
		packages, err := systemPackages(c.said)
		var got []string
		for _, p := range packages {
			got = append(got, fmt.Sprintf("[%s %s %s]", p.Package.Ecosystem, p.Package.Name, p.Version))
		}
		if err != nil {
			got = append(got, err.Error())
		}
		if text := strings.Join(got, " "); text != c.want {
			t.Errorf("got %s, want %s", text, c.want)
		}
	}
}

func TestHolesThatAreClosed(t *testing.T) {
	var a advisory
	if err := json.Unmarshal([]byte(`{"affected": [
		{"package": {"ecosystem": "Debian:12", "name": "openssl"}, "ranges": [{"events": [{"introduced": "0"}, {"fixed": "3.0.17-1"}]}]},
		{"package": {"ecosystem": "Debian:13", "name": "openssl"}, "ranges": [{"events": [{"introduced": "0"}]}]}]}`), &a); err != nil {
		t.Fatal(err)
	}
	for ecosystem, want := range map[string]bool{"Debian:12": true, "Debian:13": false, "Debian:14": false} {
		var p osvPackage
		p.Package.Ecosystem, p.Package.Name = ecosystem, "openssl"
		if a.isClosed(p) != want {
			t.Errorf("%s: want %t", ecosystem, want)
		}
	}
}
