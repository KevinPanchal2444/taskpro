package main

import "testing"

func TestLicenceFault(t *testing.T) {
	for licence, ok := range map[string]bool{
		"MIT":                    true,
		"(MIT OR GPL-3.0)":       true,
		"MIT AND ISC":            true,
		"(MIT AND CC-BY-4.0)":    false,
		"GPL-3.0":                false,
		"":                       false,
		"none":                   false,
		"SEE LICENSE IN LICENSE": false,
	} {
		if err := licenceFault("some-package", licence); (err == nil) != ok {
			t.Errorf("%q: %v", licence, err)
		}
	}
}

func TestLicenceIn(t *testing.T) {
	for text, want := range map[string]string{
		"                 Apache License\n           Version 2.0, January 2004":                               "Apache-2.0",
		"Mozilla Public License, version 2.0\n ... GNU GENERAL PUBLIC LICENSE":                                "MPL-2.0",
		"The MIT License\n\nPermission is hereby granted, free of\ncharge, to any person":                     "MIT",
		"Permission to use, copy, modify, and/or distribute this software for any":                            "ISC",
		"Redistribution and use in source and binary forms, with or without":                                  "BSD",
		"GNU LESSER GENERAL PUBLIC LICENSE\n ... Permission is hereby granted, free of charge, to any person": "GPL",
		"All rights reserved.": "unknown",
	} {
		if got := licenceIn(text); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}
