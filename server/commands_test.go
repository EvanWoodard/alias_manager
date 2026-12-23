package server

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// emptyPath hides every program, so that tests do not depend on what is installed.
func emptyPath(t *testing.T, programs ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range programs {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	return dir
}

func runWithInput(t *testing.T, a *aliasServer, input string, args ...string) error {
	t.Helper()
	a.input = bufio.NewReader(strings.NewReader(input))
	return a.RunCmd(context.Background(), args...)
}

func TestCommands(t *testing.T) {
	const start = "alias gp='git push'\nalias gs='git status'  # often\n"
	replaceGS := func(line string) string {
		return strings.Replace(start, "alias gs='git status'  # often\n", line, 1)
	}
	for _, tc := range []struct {
		name  string
		args  []string
		input string
		want  string // the alias file afterwards
		fails bool
	}{
		{"new", []string{"new", "x", "echo hi"}, "", start + "alias x='echo hi'\n", false},
		{"new unquoted", []string{"new", "x", "echo", "hi"}, "", start + "alias x='echo hi'\n", false},
		{"new unquoted with a quoted word", []string{"new", "x", "echo", "a b", "*"}, "", start + `alias x='echo '\''a b'\'' '\''*'\'''` + "\n", false},
		{"new asks for the command", []string{"new", "x"}, "echo hi\n", start + "alias x='echo hi'\n", false},
		{"new asks for everything", []string{"new"}, "x\necho hi\n", start + "alias x='echo hi'\n", false},
		{"new global", []string{"new", "-g", "G", "| grep"}, "", start + "alias -g G='| grep'\n", false},
		{"new with a dash", []string{"new", "--", "-x", "true"}, "", start + "alias -- -x='true'\n", false},
		{"new with an unknown option", []string{"new", "-x", "true"}, "", start, true},
		{"new with a variable in front", []string{"new", "x", "A=1", "B=a b", "env"}, "", start + `alias x='A=1 B='\''a b'\'' env'` + "\n", false},
		{"new global without a name", []string{"new", "-g", "", "true"}, "", start, true},
		{"new global, asks for a name", []string{"new", "-g"}, "\ntrue\n", start, true},
		{"new global in place of a regular one", []string{"new", "-g", "gs", "| sort"}, "y\n", "alias gp='git push'\nalias -g gs='| sort'\n", false},
		{"new global in place of a regular one declined", []string{"new", "-g", "gs", "| sort"}, "n\n", start, true},
		{"new without a command", []string{"new", "x", ""}, "", start, true},
		{"new again", []string{"new", "gp", "git push"}, "", start, false},

		{"replace", []string{"new", "gs", "git show"}, "y\n", replaceGS("alias gs='git show'  # often\n"), false},
		{"replace declined", []string{"new", "gs", "git show"}, "\n", start, true},
		{"replace unanswered", []string{"new", "gs", "git show"}, "", start, true},
		{"replace forced", []string{"new", "-f", "gs", "git show"}, "", replaceGS("alias gs='git show'  # often\n"), false},
		{"replace asks before the command", []string{"new", "gs"}, "n\ngit show\n", start, true},

		{"hide", []string{"new", "prog", "echo hi"}, "yes\n", start + "alias prog='echo hi'\n", false},
		{"hide declined", []string{"new", "prog", "echo hi"}, "n\n", start, true},
		{"hide a builtin", []string{"new", "cd", "echo hi"}, "n\n", start, true},
		{"hide forced", []string{"new", "--force", "prog", "echo hi"}, "", start + "alias prog='echo hi'\n", false},
		{"adding options to a word that runs others", []string{"new", "time", "time -p"}, "", start + "alias time='time -p'\n", false},
		{"adding options hides nothing", []string{"new", "prog", "prog -x"}, "", start + "alias prog='prog -x'\n", false},

		{"edit", []string{"edit", "gs", "git status -sb"}, "", replaceGS("alias gs='git status -sb'  # often\n"), false},
		{"edit without a terminal", []string{"edit", "gs"}, "git show\n", replaceGS("alias gs='git show'  # often\n"), false},
		{"edit to nothing", []string{"edit", "gs"}, "\n", start, true},
		{"edit unknown", []string{"edit", "nope", "true"}, "", start, true},

		{"rename", []string{"rename", "gs", "gst"}, "", replaceGS("alias gst='git status'  # often\n"), false},
		{"rename asks", []string{"rename"}, "gs\ngst\n", replaceGS("alias gst='git status'  # often\n"), false},
		{"rename onto another", []string{"rename", "gs", "gp"}, "y\n", "alias gp='git status'  # often\n", false},
		{"rename onto another declined", []string{"rename", "gs", "gp"}, "n\n", start, true},
		{"rename to a global one", []string{"rename", "gs", "-g", "gs"}, "", replaceGS("alias -g gs='git status'  # often\n"), false},
		{"rename onto a program", []string{"rename", "gs", "prog"}, "n\n", start, true},
		{"rename unknown", []string{"rename", "nope", "x"}, "", start, true},
		{"rename too much", []string{"rename", "gs", "x", "y"}, "", start, true},

		{"remove", []string{"remove", "gp"}, "", "alias gs='git status'  # often\n", false},
		{"remove asks", []string{"remove"}, "gp\n", "alias gs='git status'  # often\n", false},
		{"remove several", []string{"remove", "gp", "gs"}, "", "", false},
		{"remove all or nothing", []string{"remove", "gp", "nope"}, "", start, true},

		{"undo without a save", []string{"undo"}, "", start, true},
		{"unknown", []string{"nope"}, "", start, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			emptyPath(t, "prog")
			a, path := newTestServer(t, start)
			err := runWithInput(t, a, tc.input, tc.args...)
			if (err != nil) != tc.fails {
				t.Errorf("error = %v, want one: %v", err, tc.fails)
			}
			if got := readFile(t, path); got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

// At AL's own prompt nothing has split the line or removed quotes from it.
func TestTypedCommands(t *testing.T) {
	for _, tc := range []struct{ line, name, value string }{
		{`new x git status`, "x", `git status`},
		{`new x "git status"`, "x", `git status`},
		{`  new   x   echo "$HOME" | cat  `, "x", `echo "$HOME" | cat`},
		{`new x 'it'\''s'`, "x", `it's`},
		{`new x "a" "b"`, "x", `"a" "b"`},
		{`new x echo it's`, "x", `echo it's`},
		{`new -g G | grep`, "-g G", `| grep`},
		{`new "x" true`, "x", `true`},
		{`new "-g G" "| grep"`, "-g G", `| grep`},
	} {
		emptyPath(t)
		a, _ := newTestServer(t, "")
		args := typedArguments(tc.line)
		cmd, _ := args.next()
		if err := a.runCmd(context.Background(), cmd, args); err != nil {
			t.Errorf("%s: %v", tc.line, err)
		}
		if got := a.aliases[tc.name]; got != tc.value {
			t.Errorf("%s: saved %q, want %q", tc.line, got, tc.value)
		}
	}
}

func TestTypedNameWithSpaceIsRefused(t *testing.T) {
	a, path := newTestServer(t, "")
	args := typedArguments(`new "my gs" git status`)
	cmd, _ := args.next()
	if err := a.runCmd(context.Background(), cmd, args); err == nil {
		t.Errorf("no error, and the file is %q", readFile(t, path))
	}
}

// A command given as separate words has to run with the same words again.
func TestWordsSurviveTheShell(t *testing.T) {
	requireZsh(t)
	words := []string{"print", "-rl", "--", "a b", "it's", "$HOME", "*", "~", "=ls", "x=1", "", "#", "a;b", `\`, "{a,b}"}
	command, _ := shellArguments(slices.Clone(words)).rest()
	a, path := newTestServer(t, "")
	if err := a.createAlias("x", command); err != nil {
		t.Fatal(err)
	}
	if got, want := runZshAlias(t, path, "x"), strings.Join(words[3:], "\n")+"\n"; got != want {
		t.Errorf("%s printed:\n%s\nwant:\n%s", command, got, want)
	}
}

func TestEditStartsWithTheCurrentCommand(t *testing.T) {
	a, path := newTestServer(t, "alias x='echo hi'\n")
	a.editLine = func(label, text string) (string, error) {
		if label != "x:" {
			t.Errorf("label = %q", label)
		}
		return text + " there", nil
	}
	if err := a.RunCmd(context.Background(), "edit", "x"); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), "alias x='echo hi there'\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	a.editLine = func(string, string) (string, error) { return "", errNotAnswered }
	if err := a.RunCmd(context.Background(), "edit", "x"); err == nil {
		t.Error("an interrupted edit reported success")
	}
	if got, want := readFile(t, path), "alias x='echo hi there'\n"; got != want {
		t.Errorf("after an interrupted edit: got %q, want %q", got, want)
	}
}

func TestRenameDropsDefinitionsWithoutEffect(t *testing.T) {
	a, path := newTestServer(t, "alias x='old'\nalias y='true'\nalias x='new'\n")
	if err := a.RunCmd(context.Background(), "rename", "x", "z"); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), "alias y='true'\nalias z='new'\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRenameKeepsTheKind(t *testing.T) {
	a, path := newTestServer(t, "alias -g G='| grep'\n")
	if err := a.RunCmd(context.Background(), "rename", "-g", "G", "GG"); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), "alias -g GG='| grep'\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUndo(t *testing.T) {
	const before = "# notes\nalias x='true'\n"
	a, path := newTestServer(t, before)
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.RunCmd(context.Background(), "remove", "x"); err != nil {
		t.Fatal(err)
	}
	// Saving the same thing again is not a change, so undo must not stop here.
	if err := a.createAlias("y", "true"); err != nil {
		t.Fatal(err)
	}
	if err := a.createAlias("y", "true"); err != nil {
		t.Fatal(err)
	}

	for i, want := range []string{"# notes\n", "# notes\nalias y='true'\n", "# notes\n"} {
		if err := a.RunCmd(context.Background(), "undo"); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, path); got != want {
			t.Errorf("undo %d: got %q, want %q", i+1, got, want)
		}
	}

	// The alias file can hold secrets, so its copy must not be easier to read.
	info, err := os.Stat(a.previousFile())
	if err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("previous file: %v, %v; want mode 0600", info.Mode(), err)
	}
}

func TestUndoAsksAboutEditsMadeByHand(t *testing.T) {
	a, path := newTestServer(t, "alias x='true'\n")
	if err := a.createAlias("y", "true"); err != nil {
		t.Fatal(err)
	}
	edited := readFile(t, path) + "deploy() { true; }\n"
	if err := os.WriteFile(path, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}
	for _, answer := range []string{"", "n\n"} {
		if err := runWithInput(t, a, answer, "undo"); err == nil || readFile(t, path) != edited {
			t.Errorf("answer %q: error = %v, file:\n%s", answer, err, readFile(t, path))
		}
	}
	if err := runWithInput(t, a, "", "undo", "--force"); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), "alias x='true'\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if err := runWithInput(t, a, "", "undo"); err != nil || readFile(t, path) != edited {
		t.Errorf("second undo: error = %v, file:\n%s", err, readFile(t, path))
	}
}

func TestFailedSaveChangesNothing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write to read-only files")
	}
	a, path := newTestServer(t, "alias x='true'\n")
	if err := a.createAlias("y", "true"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0444); err != nil {
		t.Fatal(err)
	}
	if err := a.createAlias("z", "true"); err == nil {
		t.Error("saving to a read-only file reported success")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := runWithInput(t, a, "", "undo"); err != nil {
		t.Error(err)
	}
	if got, want := readFile(t, path), "alias x='true'\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	files, _ := filepath.Glob(path + "*.tmp")
	if len(files) > 0 {
		t.Errorf("left behind %q", files)
	}
}

func TestSavingKeepsLink(t *testing.T) {
	a, path := newTestServer(t, "")
	target := filepath.Join(t.TempDir(), "dotfile")
	if err := os.Rename(path, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := a.createAlias("x", "true"); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, target), "alias x='true'\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The shell fills in variables in double quotes when it loads the file, which
// single quotes would put off until the alias is used.
func TestFilledInAliases(t *testing.T) {
	emptyPath(t)
	const start = "alias ll=\"ls $LS_OPTS\"  # long\nalias e=$EDITOR\nalias -g 'G=| grep'\nalias ok='echo $HOME'\n"
	a, path := newTestServer(t, start)
	if err := runWithInput(t, a, "ls -l\n", "edit", "ll"); err == nil {
		t.Error("editing in place did not refuse")
	}
	if err := runWithInput(t, a, "", "new", "-f", "ll", "ls $LS_OPTS"); err != nil {
		t.Error(err)
	}
	if got := readFile(t, path); got != start {
		t.Errorf("file changed to:\n%s", got)
	}

	for _, args := range [][]string{{"ll", "la"}, {"e", "ed"}, {"-g", "G", "GG"}, {"ok", "o.k"}} {
		if err := runWithInput(t, a, "", append([]string{"rename"}, args...)...); err != nil {
			t.Error(err)
		}
	}
	want := "alias la=\"ls $LS_OPTS\"  # long\nalias ed=$EDITOR\nalias -g GG='| grep'\nalias o.k='echo $HOME'\n"
	if got := readFile(t, path); got != want {
		t.Errorf("after renaming:\n%s\nwant:\n%s", got, want)
	}
	if err := runWithInput(t, a, "echo hi\n", "edit", "o.k"); err != nil {
		t.Errorf("an ordinary alias with a variable: %v", err)
	}
}

func TestFunctionsInTheAliasFileAreNotHiddenSilently(t *testing.T) {
	emptyPath(t)
	const start = "gs() { git status; }\nfunction gd { git diff; }\n"
	for _, name := range []string{"gs", "gd"} {
		a, path := newTestServer(t, start)
		if err := runWithInput(t, a, "n\n", "new", name, "true"); err == nil || readFile(t, path) != start {
			t.Errorf("%s: error = %v, file:\n%s", name, err, readFile(t, path))
		}
	}
}

func TestDifferences(t *testing.T) {
	got := differences(
		map[string]string{"a": "1", "b": "2", "c": "3"},
		map[string]string{"b": "2", "c": "4", "D": "5"},
	)
	want := []string{"a is gone", "c runs 4", "D runs 5"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSortNames(t *testing.T) {
	got := sortNames([]string{"b", "B", "a", "-g G", "C"})
	if want := []string{"-g G", "a", "B", "b", "C"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestHiddenCommand(t *testing.T) {
	emptyPath(t, "prog")
	for _, tc := range []struct {
		name, value string
		hides       bool
	}{
		{"prog", "other", true},
		{"prog", "prog -x", false},
		{"prog", "LANG=C sudo prog -x", false},
		{"prog", "echo prog", true},
		{"-g prog", "other", true},
		{"-s prog", "other", false},
		{"cd", "pushd", true},
		{"nope", "other", false},
		{"../prog", "other", false},
	} {
		if got := hiddenCommand(tc.name, tc.value); (got != "") != tc.hides {
			t.Errorf("%s=%q: got %q, want hidden: %v", tc.name, tc.value, got, tc.hides)
		}
	}
}
