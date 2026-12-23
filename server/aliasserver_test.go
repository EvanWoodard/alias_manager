package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// newTestServer uses a throwaway folder.
func newTestServer(t *testing.T, content string) (*aliasServer, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "zsh_alias")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	a := &aliasServer{path: dir, file: "zsh_alias"}
	a.checkAliases()
	return a, path
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// zshAlias returns what zsh thinks the alias is after sourcing the file.
func zshAlias(t *testing.T, path, name string) string {
	t.Helper()
	cmd := exec.Command("zsh", "-f", "-c", `source "$1" || exit 1; print -rn -- "${aliases[$2]-}${galiases[$2]-}"`, "zsh", path, name)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || stderr.Len() > 0 {
		t.Fatalf("zsh could not load the file: %v %s\n%s", err, stderr.String(), readFile(t, path))
	}
	return string(out)
}

// runZshAlias returns what the alias prints when it is used as a command.
func runZshAlias(t *testing.T, path, name string) string {
	t.Helper()
	out, err := exec.Command("zsh", "-f", "-c", `setopt aliases; source "$1"; eval "$2"`, "zsh", path, name).CombinedOutput()
	if err != nil {
		t.Fatalf("%s failed: %v\n%s", name, err, out)
	}
	return string(out)
}

func requireZsh(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("zsh"); err != nil {
		t.Skip("zsh is not installed")
	}
}

var commands = []string{
	`echo 'hi' it's`,
	`'`, `''`, `'''`, `a''b`, `'quoted'`, `it's`,
	`echo "double" \"escaped\"`,
	`echo $HOME $(date) ` + "`date`",
	`back\slash \' \\ end\`,
	`a=b c=d # not a comment`,
	`ls | grep x && echo "it's" > /dev/null; true`,
	` leading and trailing `,
	"two\nlines", "\nit's\nthree'\n",
	`awk '{print $1}'`,
	`é ü 日本`,
	``,
}

func TestCommandsRoundTrip(t *testing.T) {
	for _, command := range commands {
		a, path := newTestServer(t, "# notes\n")
		a.createAlias("x", command)
		a.createAlias("after", "true")

		loaded := &aliasServer{path: a.path, file: a.file}
		loaded.checkAliases()
		if got := loaded.aliases["x"]; got != command {
			t.Errorf("saved %q, loaded %q from\n%s", command, got, readFile(t, path))
		}

		a.removeAlias("x")
		a.removeAlias("after")
		if got := readFile(t, path); got != "# notes\n" {
			t.Errorf("removing %q left %q", command, got)
		}
	}
}

func TestCommandsRoundTripThroughZsh(t *testing.T) {
	requireZsh(t)
	for _, command := range commands {
		a, path := newTestServer(t, "")
		a.createAlias("x", command)
		if got := zshAlias(t, path, "x"); got != command {
			t.Errorf("saved %q, zsh loaded %q", command, got)
		}
	}
}

func TestNamesRoundTripThroughZsh(t *testing.T) {
	requireZsh(t)
	for _, name := range []string{"..", "-", "~", "?", "it's", "-g G"} {
		a, path := newTestServer(t, "")
		a.createAlias(name, "it's")
		if got := zshAlias(t, path, strings.TrimPrefix(name, "-g ")); got != "it's" {
			t.Errorf("%s: zsh loaded %q from\n%s", name, got, readFile(t, path))
		}
		a.checkAliases()
		if got := a.aliases[name]; got != "it's" {
			t.Errorf("%s: loaded %q", name, got)
		}
	}
}

func TestInvalidNamesLeaveFileAlone(t *testing.T) {
	for _, name := range []string{"", " ", "a b", "a=b"} {
		a, path := newTestServer(t, "# notes\n")
		a.createAlias(name, "true")
		if got := readFile(t, path); got != "# notes\n" {
			t.Errorf("name %q changed the file to %q", name, got)
		}
	}
}

const handWritten = `# my notes
export FOO='bar'

alias ll='ls -l'   # long list
alias one=1 two=2
alias multi='first
second'
alias dq="echo \"hi\" $HOME"
alias sub=$(echo hi)

mkcd() {
	mkdir -p "$1" && cd "$1"
}
`

func TestSavingKeepsHandWrittenContent(t *testing.T) {
	a, path := newTestServer(t, handWritten)

	a.createAlias("new", "echo new")
	if got, want := readFile(t, path), handWritten+"alias new='echo new'\n"; got != want {
		t.Errorf("after create:\n%s\nwant:\n%s", got, want)
	}

	a.createAlias("ll", "ls -la")
	a.removeAlias("new")
	want := strings.Replace(handWritten, "'ls -l'", "'ls -la'", 1)
	if got := readFile(t, path); got != want {
		t.Errorf("after update and remove:\n%s\nwant:\n%s", got, want)
	}

	a.removeAlias("multi")
	want = strings.Replace(want, "alias multi='first\nsecond'\n", "", 1)
	if got := readFile(t, path); got != want {
		t.Errorf("after removing a multi-line alias:\n%s\nwant:\n%s", got, want)
	}
}

func TestSavingKeepsEditsMadeWhileRunning(t *testing.T) {
	a, path := newTestServer(t, "")
	edited := "# added later\nalias mine=ls"
	if err := os.WriteFile(path, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}
	a.createAlias("x", "true")
	if got, want := readFile(t, path), edited+"\nalias x='true'\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSavingRepairsLinesFromEarlierVersions(t *testing.T) {
	a, path := newTestServer(t, "alias ga=git add --all\nalias t='echo 'hi' it's'\nf() { true; }\n")
	a.createAlias("x", "true")
	want := "alias ga='git add --all'\nalias t='echo '\\''hi'\\'' it'\\''s'\nf() { true; }\nalias x='true'\n"
	if got := readFile(t, path); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// This looks like what an earlier version wrote for a value with quotes in it.
func TestSavingKeepsQuotesInsideMultiLineAliases(t *testing.T) {
	const start = "alias first='awk '\"'\"'\n{ print $1 }\n'\"'\"''\n"
	a, path := newTestServer(t, start)
	a.createAlias("x", "true")
	if got, want := readFile(t, path), start+"alias x='true'\n"; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestDefaultAliasesLoad(t *testing.T) {
	requireZsh(t)
	_, path := newTestServer(t, DefaultAliases)
	if got := zshAlias(t, path, "ga"); got != "git add --all" {
		t.Errorf("ga = %q", got)
	}
}
