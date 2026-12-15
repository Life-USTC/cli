package main

import (
	"slices"
	"testing"
)

func TestAPIPathsOnlyOmitsFullyRetiredPaths(t *testing.T) {
	contract := []byte(`{"paths":{
		"/retired":{"get":{"deprecated":true,"x-retired":true},"parameters":[]},
		"/all-retired":{"get":{"x-retired":true},"head":{"x-retired":true}},
		"/mixed":{"get":{"x-retired":true},"post":{}},
		"/deprecated":{"get":{"deprecated":true}},
		"/explicitly-active":{"get":{"x-retired":false}},
		"/string-extension":{"get":{"x-retired":"true"}},
		"/unrecognized-extension":{"get":{"X-RETIRED":true}},
		"/path-extension":{"x-retired":true,"get":{}},
		"/reference":{"$ref":"other.json#/paths/item"},
		"/metadata-only":{"parameters":[]}
	}}`)

	got, err := apiPaths(contract)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/deprecated", "/explicitly-active", "/metadata-only", "/mixed", "/path-extension",
		"/reference", "/string-extension", "/unrecognized-extension",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("apiPaths = %v, want %v", got, want)
	}
}
