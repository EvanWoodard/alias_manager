package server

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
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
		const before = "alias foo='echo FOO'\n"
		file := filepath.Join(t.TempDir(), "zsh_alias")
		if err := os.WriteFile(file, []byte(before), 0644); err != nil {
			t.Fatal(err)
		}
		a := &aliasServer{
			input: bufio.NewReader(strings.NewReader(tc.input)),
			path:  filepath.Dir(file),
			file:  filepath.Base(file),
		}
		a.RunCmd(context.Background(), tc.cmd)
		after, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != before {
			t.Errorf("%s with input %q changed the alias file to:\n%s", tc.cmd, tc.input, after)
		}
	}
}
