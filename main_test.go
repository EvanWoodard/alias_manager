package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/EvanWoodard/alias_manager/server"
)

const zshrc = ".zshrc"

// TestMain lets the test binary stand in for the tool, so that tests run it as
// a separate process with its own home folder.
func TestMain(m *testing.M) {
	if os.Getenv("AM_TEST_RUN_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func requireZsh(t *testing.T) string {
	t.Helper()
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh is not installed")
	}
	return zsh
}

func envWithHome(home string, extra ...string) []string {
	return append(append(os.Environ(), "HOME="+home, "ZDOTDIR="+home, "TERM=xterm", "SHELL=/bin/zsh"), extra...)
}

// tool returns the command that runs the tool with a home folder of its own.
func tool(home string, args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = envWithHome(home, "AM_TEST_RUN_MAIN=1")
	return cmd
}

// save removes a starter alias, which rewrites the file after a single prompt.
func save(t *testing.T, home string, extraEnv ...string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "remove")
	cmd.Env = envWithHome(home, append(extraEnv, "AM_TEST_RUN_MAIN=1")...)
	cmd.Stdin = strings.NewReader("gp\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("save failed: %v\n%s", err, out)
	}
}

func TestSaveLeavesUnpreparedZshRunning(t *testing.T) {
	zsh := requireZsh(t)
	home := t.TempDir()

	script := filepath.Join(home, "job.zsh")
	if err := os.WriteFile(script, []byte("print ready\nread -r line\nprint finished\n"), 0644); err != nil {
		t.Fatal(err)
	}
	job := exec.Command(zsh, "-f", script)
	stdin, _ := job.StdinPipe()
	stdout, _ := job.StdoutPipe()
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	defer job.Process.Kill()
	ready := make([]byte, len("ready\n"))
	if _, err := stdout.Read(ready); err != nil {
		t.Fatal(err)
	}

	// Report only this job as running, so that a version of the tool that
	// signals shells cannot reach the real ones on the machine running the test.
	bin := t.TempDir()
	fakePs := "#!/bin/sh\necho \"$AM_TEST_JOB_PID ? S 0:00 /bin/zsh job.zsh\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ps"), []byte(fakePs), 0755); err != nil {
		t.Fatal(err)
	}
	save(t, home,
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"AM_TEST_JOB_PID="+strconv.Itoa(job.Process.Pid))

	// A signal would have been sent in the background, so give it time to land.
	time.Sleep(300 * time.Millisecond)
	stdin.Write([]byte("go\n"))
	if err := job.Wait(); err != nil {
		t.Fatalf("saving an alias ended an unrelated zsh script: %v", err)
	}
}

// An idle prompt must know a new alias on the very next line it is given.
func TestOpenShellPicksUpSavedAlias(t *testing.T) {
	zsh := requireZsh(t)
	home := t.TempDir()
	save(t, home)

	// zpty gives the shell a real terminal, which its line editor needs.
	driver := `
zmodload zsh/zpty || exit 77
zpty shell "$1 -i"
zpty -w shell 'PS1=; print rea""dy'
zpty -r -m shell out '*ready*' || exit 2
sleep 0.5
print "alias amtest='print picked-\"\"up'" >> $HOME/.zsh/am/zsh_alias
zpty -w shell 'amtest || print fai""led; print do""ne'
zpty -r -m shell out '*done*' || exit 3
print -r -- "$out"
zpty -d shell
`
	cmd := exec.Command(zsh, "-f", "-c", driver, "driver", zsh)
	cmd.Env = envWithHome(home)
	out, err := cmd.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 77 {
		t.Skip("zsh was built without zpty")
	}
	if err != nil {
		t.Fatalf("driver failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "picked-up") {
		t.Fatalf("open shell did not pick up the new alias:\n%s", out)
	}
}

func TestSetupUpgradesExistingRCOnce(t *testing.T) {
	home := t.TempDir()
	rc := filepath.Join(home, zshrc)
	existing := "export MINE=1\n" + server.ImportAlias
	if err := os.WriteFile(rc, []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if out, err := tool(home, "list").CombinedOutput(); err != nil {
			t.Fatalf("list failed: %v\n%s", err, out)
		}
	}

	got, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	if want := existing + server.ImportReload; string(got) != want {
		t.Fatalf("got .zshrc:\n%s\nwant:\n%s", got, want)
	}
}

// Removing an alias must take it out of a shell that is already open, and leave
// alone everything the alias file did not define.
func TestOpenShellDropsRemovedAlias(t *testing.T) {
	zsh := requireZsh(t)
	home := t.TempDir()
	save(t, home)

	aliases := "alias amgone='print gone'\nalias amstay='print stay'\nalias amredef='print old'\n" +
		"alias -g AMGLOB='x'\nalias -s amsuf='print'\nalias -- -amdash='x'\nalias 'am?quoted'='x'\n"
	if err := os.WriteFile(filepath.Join(home, ".zsh", "am", zshAlias), []byte(aliases), 0644); err != nil {
		t.Fatal(err)
	}
	rc := filepath.Join(home, zshrc)
	contents, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	// A strict option that people set must not break the hook.
	contents = append([]byte("alias ammine='print mine'\nsetopt no_unset\n"), contents...)
	if err := os.WriteFile(rc, contents, 0644); err != nil {
		t.Fatal(err)
	}

	driver := `
zmodload zsh/zpty || exit 77
zpty shell "$1 -i"
zpty -w shell 'PS1=; alias amredef="print new"; print rea""dy'
zpty -r -m shell out '*ready*' || exit 2
sleep 0.5
print 'amgone' | AM_TEST_RUN_MAIN=1 "$2" remove >/dev/null || exit 4
print "alias amstay='print stay'" > $HOME/.zsh/am/zsh_alias
zpty -w shell 'print "le""ft"; alias; alias -s; print do""ne'
zpty -r -m shell out '*done*' || exit 3
print -r -- "$out"
zpty -d shell
`
	cmd := exec.Command(zsh, "-f", "-c", driver, "driver", zsh, os.Args[0])
	cmd.Env = envWithHome(home)
	out, err := cmd.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 77 {
		t.Skip("zsh was built without zpty")
	}
	if err != nil {
		t.Fatalf("driver failed: %v\n%s", err, out)
	}
	_, left, found := strings.Cut(string(out), "left")
	if !found {
		t.Fatalf("no answer from the open shell:\n%s", out)
	}
	for _, want := range []string{"amstay='print stay'", "ammine='print mine'", "amredef='print new'"} {
		if !strings.Contains(left, want) {
			t.Errorf("open shell lost %s", want)
		}
	}
	for _, gone := range []string{"amgone", "AMGLOB", "amsuf", "amdash", "am?quoted"} {
		if strings.Contains(left, gone) {
			t.Errorf("open shell kept %s", gone)
		}
	}
	if t.Failed() {
		t.Logf("open shell has:\n%s", left)
	}
}

// A list has to be clean enough to pipe, and a failure visible to a script.
func TestOutputAndExitStatus(t *testing.T) {
	home := t.TempDir()
	if out, err := tool(home, "new", "zz", "echo", "a b").CombinedOutput(); err != nil {
		t.Fatalf("new failed: %v\n%s", err, out)
	}

	out, err := tool(home, "list").Output()
	if err != nil {
		t.Fatal(err)
	}
	want := "ga  git add --all\ngc  git commit -m\ngp  git push\nzz  echo 'a b'\n"
	if string(out) != want {
		t.Errorf("list printed:\n%s\nwant:\n%s", out, want)
	}

	for _, args := range [][]string{{"remove", "nope"}, {"bogus"}, {"new", "ga", "true"}} {
		cmd := tool(home, args...)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Run(); err == nil || stderr.Len() == 0 {
			t.Errorf("%v: got error %v and message %q, want a failure that is explained", args, err, stderr.String())
		}
	}
}

func TestSavesAtTheSameTimeAllCount(t *testing.T) {
	home := t.TempDir()
	if out, err := tool(home, "list").CombinedOutput(); err != nil {
		t.Fatalf("list failed: %v\n%s", err, out)
	}
	const saves = 20
	var running []*exec.Cmd
	for i := range saves {
		cmd := tool(home, "new", "parallel"+strconv.Itoa(i), "true")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		running = append(running, cmd)
	}
	for _, cmd := range running {
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}
	out, err := tool(home, "search", "parallel").Output()
	if got := strings.Count(string(out), "\n"); err != nil || got != saves {
		t.Errorf("%d of %d aliases were saved, %v", got, saves, err)
	}
}

func TestHelpAndVersionSetNothingUp(t *testing.T) {
	home := t.TempDir()
	for _, arg := range []string{"help", "--help", "version", "--version"} {
		if out, err := tool(home, arg).Output(); err != nil || len(out) == 0 {
			t.Errorf("%s: %v, printed %q", arg, err, out)
		}
	}
	files, err := os.ReadDir(home)
	if err != nil || len(files) > 0 {
		t.Errorf("home folder has %v, %v; want it empty", files, err)
	}
}

// Editing starts with the current command on the line, so that only the change
// has to be typed.
func TestEditInTerminal(t *testing.T) {
	zsh := requireZsh(t)
	for _, tc := range []struct{ name, editors, keys, want string }{
		{"zsh", "zsh", ` -sb\n`, "git status -sb"},
		{"bash", "bash", ` -sb\n`, "git status -sb"},
		{"interrupted", "zsh", ` -sb\x03`, "git status"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Offer only one shell, so that the test knows which one is used.
			editor, err := exec.LookPath(tc.editors)
			if err != nil {
				t.Skipf("%s is not installed", tc.editors)
			}
			version, _ := exec.Command(editor, "-c", "echo $BASH_VERSION").Output()
			if strings.HasPrefix(string(version), "3.") {
				t.Skip("this bash cannot start with text on the line")
			}
			stty, err := exec.LookPath("stty")
			if err != nil {
				t.Skip("stty is not installed")
			}
			bin := t.TempDir()
			if err := os.Symlink(editor, filepath.Join(bin, tc.editors)); err != nil {
				t.Fatal(err)
			}
			home := t.TempDir()
			if out, err := tool(home, "new", "zz", "git status").CombinedOutput(); err != nil {
				t.Fatalf("new failed: %v\n%s", err, out)
			}

			driver := `
zmodload zsh/zpty zsh/zselect || exit 77
PATH=$3 AM_TEST_RUN_MAIN=1
export PATH AM_TEST_RUN_MAIN
zpty tool "trap : INT; ${(q)1} edit zz; $4 -a; print fin\"\"ished"
zpty -r -m tool out '*zz:*' || exit 2
zselect -t 50
zpty -w -n tool "${(g::)2}"
zpty -r -m tool out '*finished*' || exit 3
print -r -- "$out"
`
			cmd := exec.Command(zsh, "-f", "-c", driver, "driver", os.Args[0], tc.keys, bin, stty)
			cmd.Env = envWithHome(home)
			out, err := cmd.CombinedOutput()
			if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 77 {
				t.Skip("zsh was built without zpty")
			}
			if err != nil {
				t.Fatalf("driver failed: %v\n%s", err, out)
			}
			if !slices.Contains(strings.Fields(string(out)), "icanon") {
				t.Errorf("the terminal was not put back in order:\n%s", out)
			}
			list, err := tool(home, "search", "zz").Output()
			if want := "zz  " + tc.want + "\n"; err != nil || string(list) != want {
				t.Fatalf("after editing: %q, %v; want %q\nterminal:\n%s", list, err, want, out)
			}
		})
	}
}

// bashSession types lines into an interactive bash and returns what it prints.
// AM_TEST_BASH picks a bash other than the one in the path.
func bashSession(t *testing.T, home string, lines ...string) string {
	t.Helper()
	bash := os.Getenv("AM_TEST_BASH")
	if bash == "" {
		var err error
		if bash, err = exec.LookPath("bash"); err != nil {
			t.Skip("bash is not installed")
		}
	}
	cmd := exec.Command(bash, "-i")
	cmd.Env = envWithHome(home, "AM_TOOL="+os.Args[0], "AM_FILE="+reloadAfter, "PS1=", "HISTFILE=")
	cmd.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash failed: %v\n%s", err, out)
	}
	return string(out)
}

// setUpBash returns a home folder in which bash loads the given alias file.
func setUpBash(t *testing.T, aliases string) string {
	t.Helper()
	home := t.TempDir()
	cmd := tool(home, "list")
	cmd.Env = append(cmd.Env, "SHELL=/bin/bash")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("setup failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(home, zshrc)); err == nil {
		t.Error("setting up bash created a .zshrc")
	}
	if err := os.WriteFile(filepath.Join(home, ".zsh", "am", zshAlias), []byte(aliases), 0644); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestBashLoadsSharedAliases(t *testing.T) {
	home := setUpBash(t, "alias one='echo \"it'\\''s\" one'\nalias -g GLOB='| cat'\nalias -s txt='cat'\n"+
		"alias -- -='echo dash'\nalias two='echo two' three='echo three'\ndeclare amvar=kept\n")
	out := bashSession(t, home, "one", "two; three", "-", "echo $amvar", "alias")
	for _, want := range []string{"it's one\n", "two\nthree\n", "dash\n", "kept\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, unwanted := range []string{"invalid", "GLOB", "txt", "not found"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("unexpected %q", unwanted)
		}
	}
	if t.Failed() {
		t.Logf("bash printed:\n%s", out)
	}
}

func TestOpenBashPicksUpChanges(t *testing.T) {
	home := setUpBash(t, "alias amgone='echo gone'\nalias amstay='echo stay'\nalias amredef='echo old'\n")
	rc := filepath.Join(home, ".bashrc")
	contents, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	// Strict options and a prompt command that people set must keep working.
	contents = append([]byte("alias ammine='echo mine'\nset -u\nPROMPT_COMMAND='amstatus=$?'\n"), contents...)
	if err := os.WriteFile(rc, contents, 0644); err != nil {
		t.Fatal(err)
	}

	out := bashSession(t, home,
		`AM_TEST_RUN_MAIN=1 "$AM_TOOL" new amadded "echo added" </dev/null`,
		"amadded",
		"alias amredef='echo new'",
		`AM_TEST_RUN_MAIN=1 "$AM_TOOL" remove amgone amredef </dev/null`,
		"(exit 7)",
		"echo status $amstatus",
		"echo left; alias",
	)
	_, left, found := strings.Cut(out, "left\n")
	if !found || !strings.Contains(out, "\nadded\n") || !strings.Contains(out, "status 7\n") {
		t.Errorf("new alias or prompt command did not work")
	}
	for _, want := range []string{"amadded=", "amstay=", "ammine=", "amredef='echo new'"} {
		if !strings.Contains(left, want) {
			t.Errorf("open bash lost %s", want)
		}
	}
	if strings.Contains(left, "amgone") {
		t.Error("open bash kept amgone")
	}
	if t.Failed() {
		t.Logf("bash printed:\n%s", out)
	}
}

// The aliases that a shell has loaded must not get in the way when it reads the
// file again: a function cannot be defined under the name of an alias, and an
// alias inside a function of its own would make that call itself forever.
const reloadBefore = "alias amfn='echo old'\nalias pwd='ampwd'\nalias amkeep='echo keep'\n"
const reloadAfter = "amfn() { echo \"fn $1\"; }\nampwd() { pwd; }\nalias pwd='ampwd'\nalias amkeep='echo keep'\n"

func TestOpenBashReadsFunctionsAgain(t *testing.T) {
	home := setUpBash(t, reloadBefore)
	out := bashSession(t, home,
		"cd /",
		`printf '%s' "$AM_FILE" > ~/.zsh/am/zsh_alias`,
		"amfn one; amkeep; pwd",
		"source ~/.bashrc; amfn two")
	if !strings.Contains(out, "\nfn one\nkeep\n/\n") || !strings.Contains(out, "\nfn two\n") {
		t.Errorf("bash printed:\n%s", out)
	}
}

func TestOpenZshReadsFunctionsAgain(t *testing.T) {
	zsh := requireZsh(t)
	home := t.TempDir()
	save(t, home)
	aliasFile := filepath.Join(home, ".zsh", "am", zshAlias)
	if err := os.WriteFile(aliasFile, []byte(reloadBefore), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(zsh, "-f", "-c", `
setopt aliases # off in scripts
source ~/.zshrc
cd /
print -rn -- "$AM_FILE" > ~/.zsh/am/zsh_alias
_am_reload
eval 'amfn one; amkeep; pwd'
`)
	cmd.Env = envWithHome(home, "AM_FILE="+reloadAfter)
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != "fn one\nkeep\n/\n" {
		t.Errorf("zsh printed, %v:\n%s", err, out)
	}
}

// Earlier versions wrote aliases without quotes, which bash complains about.
func TestBashStartsQuietly(t *testing.T) {
	home := setUpBash(t, "alias ga=git add --all\nalias gc=git commit -m\nalias a/b='x'\nalias amok='echo fine'\n")
	out := bashSession(t, home, "export PROMPT_COMMAND", `"$BASH" --norc -i <<< 'echo child'`, "amok")
	for _, unwanted := range []string{"not found", "invalid"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("unexpected %q in:\n%s", unwanted, out)
		}
	}
	if !strings.Contains(out, "child\n") || !strings.Contains(out, "fine\n") {
		t.Errorf("bash printed:\n%s", out)
	}
}
