package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/EvanWoodard/alias_manager/server"
)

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
	return append(append(os.Environ(), "HOME="+home, "ZDOTDIR="+home, "TERM=xterm"), extra...)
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
	save(t, home)
	save(t, home)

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
