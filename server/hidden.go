package server

import (
	"fmt"
	"os/exec"
	"strings"
)

// shellWords are the commands and reserved words built into zsh or bash that
// people type at a prompt. Most have no program of the same name to find.
var shellWords = wordSet(`
	. : [ [[ { } ! alias autoload bg bindkey break builtin case cd command
	continue coproc declare dirs disown do done echo elif else emulate esac eval
	exec exit export false fc fg fi for foreach function getopts hash help
	history if jobs kill let local logout noglob popd print printf pushd pwd read
	readonly rehash repeat return select set setopt shift shopt source suspend
	test then time times trap true type typeset ulimit umask unalias unfunction
	unset unsetopt until vared wait whence where which while zmodload zstyle`)

// runners are put in front of a command without changing which one runs.
var runners = wordSet("builtin command exec nice nocorrect noglob nohup sudo time")

func wordSet(words string) map[string]bool {
	set := make(map[string]bool)
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

// hiddenCommand describes the command that an alias would keep the user from
// reaching by name, or returns "" if there is none.
func hiddenCommand(name, value string) string {
	// Suffix aliases are for file endings, which are not commands.
	if strings.HasPrefix(name, "-s ") {
		return ""
	}
	name = strings.TrimPrefix(name, "-g ")
	// Adding options, as in ls='ls -l', still runs the command.
	if runsCommand(value, name) {
		return ""
	}
	if shellWords[name] {
		return fmt.Sprintf("%s is built into the shell", name)
	}
	if strings.Contains(name, "/") {
		return ""
	}
	if path, err := exec.LookPath(name); err == nil {
		return fmt.Sprintf("%s is already a command (%s)", name, path)
	}
	return ""
}

// runsCommand reports whether a command starts by running the named one.
func runsCommand(command, name string) bool {
	for _, word := range strings.Fields(command) {
		if word == name {
			return true
		}
		if !runners[word] && !isAssignment(word) {
			return false
		}
	}
	return false
}

// isAssignment reports whether word sets a variable, as in LANG=C sort.
func isAssignment(word string) bool {
	name, _, ok := strings.Cut(word, "=")
	return ok && name != "" && strings.Trim(name, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_") == ""
}
