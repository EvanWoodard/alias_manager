package server

import (
	"bufio"
	"strings"
	"testing"
)

func TestReadLine(t *testing.T) {
	a := &aliasServer{input: bufio.NewReader(strings.NewReader("remove\n\nfoo"))}

	// One reader is shared by every prompt, so piped lines are not lost between them,
	// and an empty line is not mistaken for the end of input.
	for _, want := range []string{"remove", "", "foo"} {
		got, ok := a.readLine()
		if !ok || got != want {
			t.Fatalf("readLine() = %q, %v; want %q, true", got, ok, want)
		}
	}
	if got, ok := a.readLine(); ok {
		t.Fatalf("readLine() at end of input = %q, true; want false", got)
	}
}

func TestCommandsChangeNothingWhenInputEnds(t *testing.T) {
	for _, tc := range []struct{ cmd, input string }{
		{"new", ""},
		{"new", "foo\n"},
		{"remove", ""},
	} {
		// path is a missing folder, so a write would not reach a real alias file.
		a := &aliasServer{
			input:   bufio.NewReader(strings.NewReader(tc.input)),
			aliases: map[string]string{"foo": "echo FOO"},
			path:    t.TempDir() + "/missing",
		}
		a.RunCmd(nil, tc.cmd)
		if len(a.aliases) != 1 || a.aliases["foo"] != "echo FOO" {
			t.Errorf("%s with input %q changed the aliases to %v", tc.cmd, tc.input, a.aliases)
		}
	}
}
