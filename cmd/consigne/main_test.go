package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "v1.2.3"

	tests := []struct {
		name       string
		args       []string
		code       int
		stdout     string
		stderrHint string
	}{
		{"no arguments", nil, 0, usage, ""},
		{"help", []string{"--help"}, 0, usage, ""},
		{"version", []string{"--version"}, 0, "consigne 1.2.3\n", ""},
		{"unknown flag", []string{"--nope"}, 2, "", "nope"},
		{"unknown command", []string{"nope", "x"}, 2, "", `"nope x"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, streams{out: &stdout, err: &stderr}); code != tt.code {
				t.Errorf("run(%q) = %d, want %d", tt.args, code, tt.code)
			}
			if got := stdout.String(); got != tt.stdout {
				t.Errorf("stdout = %q, want %q", got, tt.stdout)
			}
			if got := stderr.String(); !strings.Contains(got, tt.stderrHint) || (tt.stderrHint == "" && got != "") {
				t.Errorf("stderr = %q, want it to mention %q", got, tt.stderrHint)
			}
		})
	}
}

func TestVersionStringFallsBack(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = ""

	// A test binary's module version is "(devel)" or empty.
	if got := versionString(); got == "" || strings.HasPrefix(got, "v") {
		t.Errorf("versionString() = %q, want a version without a leading v", got)
	}
}
