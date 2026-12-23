package server

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// SetupShells makes the user's shell load the alias file, by adding to its
// startup file if that has not been done yet.
func SetupShells(home string) {
	shell := "zsh"
	if filepath.Base(os.Getenv("SHELL")) == "bash" {
		shell = "bash"
	}
	complainIf(setupShell(home, shell))

	// Someone who moved to bash may still use a zsh that was set up before, and
	// its startup file has to be kept current.
	if shell != "zsh" {
		contents, _ := os.ReadFile(filepath.Join(home, ".zshrc"))
		if strings.Contains(string(contents), ImportAlias) {
			complainIf(setupShell(home, "zsh"))
		}
	}
}

func complainIf(err error) {
	if err != nil {
		complain(err)
	}
}

// setupShell adds what is missing from the startup files of a shell.
func setupShell(home, shell string) error {
	files := []string{".zshrc"}
	blocks := []block{{mark: ImportAlias, text: ImportAlias}, {mark: ImportReload, text: ImportReload}}
	if shell == "bash" {
		files = bashStartupFiles(home, runtime.GOOS)
		blocks = []block{{mark: ". ~/.zsh/am/" + bashReloadFile, text: ImportBash}}
	}

	var errs []error
	for _, name := range files {
		added, err := addMissing(filepath.Join(home, name), blocks)
		if err != nil {
			errs = append(errs, fmt.Errorf("could not set up %s: %w", shell, err))
		}
		if added {
			notify(fmt.Sprintf("Added alias manager to ~/%s. Terminals that are already open need \"source ~/%s\" once to pick up alias changes", name, name))
		}
	}
	return errors.Join(errs...)
}

// sourcesBashrc finds a command that reads ~/.bashrc. Only naming the file, as in
// a comment, does not count. Missing an unusual way to read it does no harm,
// because the aliases are then loaded twice.
var sourcesBashrc = regexp.MustCompile(`(?m)^[ \t]*(?:[^#\n]*(?:&&|\|\||;|\{|then)[ \t]*)?(?:\\?\.|source)[ \t]+\S*/\.bashrc\b`)

// bashStartupFiles returns the files that need to load the aliases. On macOS a
// new terminal is a login shell, for which bash reads another file than .bashrc.
func bashStartupFiles(home, goos string) []string {
	files := []string{".bashrc"}
	if goos != "darwin" {
		return files
	}
	// bash reads only the first of these that exists, so adding a new
	// .bash_profile beside one of the others would switch the other one off.
	for _, name := range []string{".bash_profile", ".bash_login", ".profile"} {
		contents, err := os.ReadFile(filepath.Join(home, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if sourcesBashrc.Match(contents) {
			return files
		}
		return append(files, name)
	}
	return append(files, ".bash_profile")
}

// block is text for a startup file, which already has it if it contains mark.
type block struct{ mark, text string }

// addMissing adds the blocks that the file does not have yet, and reports
// whether there were any.
func addMissing(path string, blocks []block) (bool, error) {
	contents, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	missing := ""
	for _, b := range blocks {
		if !strings.Contains(string(contents), b.mark) {
			missing += b.text
		}
	}
	if missing == "" {
		return false, nil
	}

	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return false, err
	}
	_, err = file.WriteString(missing)
	return err == nil, errors.Join(err, file.Close())
}
