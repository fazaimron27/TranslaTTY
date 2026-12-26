package main

import "testing"

// TestVersionLine pins the version subcommand's output format: the binary
// name followed by the version the build carries (the default, or the tag
// version injected by goreleaser via -ldflags).
func TestVersionLine(t *testing.T) {
	original := version
	version = "9.9.9-test"
	defer func() { version = original }()

	if got, want := versionLine(), "translattey 9.9.9-test"; got != want {
		t.Errorf("versionLine() = %q, want %q", got, want)
	}
}

// TestDefaultVersion is the current release's version; bump it together with
// the release tag.
func TestDefaultVersion(t *testing.T) {
	if version != "0.0.11" {
		t.Errorf("default version = %q, want 0.0.11", version)
	}
}
