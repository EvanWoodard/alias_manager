package server

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// historyFile is a file in which a shell keeps the commands that were typed.
type historyFile struct {
	path  string
	shell string
}

// historyFiles returns the places where the history of zsh and bash can be.
func historyFiles(home string) []historyFile {
	zdotdir := os.Getenv("ZDOTDIR")
	if zdotdir == "" {
		zdotdir = home
	}
	files := []historyFile{
		{filepath.Join(zdotdir, ".zsh_history"), "zsh"},
		{filepath.Join(home, ".zsh_history"), "zsh"},
		{filepath.Join(home, ".zhistory"), "zsh"},
		{filepath.Join(home, ".bash_history"), "bash"},
	}
	// Set only if the user exports it, which few do.
	if path := os.Getenv("HISTFILE"); path != "" {
		shell := "zsh"
		if strings.Contains(filepath.Base(path), "bash") || filepath.Base(os.Getenv("SHELL")) == "bash" {
			shell = "bash"
		}
		files = append(files, historyFile{path, shell})
	}

	var unique []historyFile
	seen := make(map[string]bool)
	for _, file := range files {
		if path := filepath.Clean(file.path); !seen[path] {
			seen[path] = true
			unique = append(unique, file)
		}
	}
	return unique
}

// readHistory returns the commands in the history files that exist.
func readHistory(files []historyFile) []string {
	var commands []string
	for _, file := range files {
		content, err := os.ReadFile(file.path)
		if err != nil {
			continue
		}
		if file.shell == "zsh" {
			commands = append(commands, parseZshHistory(content)...)
		} else {
			commands = append(commands, parseBashHistory(string(content))...)
		}
	}
	return commands
}

// zshHistoryTimes matches what zsh puts in front of a command when its
// EXTENDED_HISTORY option is on: the start time and the duration.
var zshHistoryTimes = regexp.MustCompile(`^: \d+:\d+;`)

func parseZshHistory(content []byte) []string {
	var commands []string
	command := ""
	for _, line := range strings.Split(unmetafy(content), "\n") {
		// A command with several lines has a backslash at the end of each but the last.
		if strings.HasSuffix(line, `\`) {
			command += strings.TrimSuffix(line, `\`) + "\n"
			continue
		}
		command += line
		commands = append(commands, zshHistoryTimes.ReplaceAllString(command, ""))
		command = ""
	}
	return commands
}

// unmetafy undoes the way zsh writes special bytes in its history: a marker, and
// then the byte with one bit flipped.
func unmetafy(content []byte) string {
	const marker = 0x83
	var out strings.Builder
	for i := 0; i < len(content); i++ {
		if content[i] == marker && i+1 < len(content) {
			i++
			out.WriteByte(content[i] ^ 32)
			continue
		}
		out.WriteByte(content[i])
	}
	return out.String()
}

// bashHistoryTime matches the line with the time that bash can put before each
// command.
var bashHistoryTime = regexp.MustCompile(`^#\d+$`)

func parseBashHistory(content string) []string {
	var commands []string
	for _, line := range strings.Split(content, "\n") {
		if !bashHistoryTime.MatchString(line) {
			commands = append(commands, line)
		}
	}
	return commands
}
