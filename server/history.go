package server

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// historyFile is a file in which a shell keeps the commands that were typed.
type historyFile struct {
	path  string
	shell string
}

// historyFiles returns the files that hold the history of zsh and bash.
func historyFiles(home string) []historyFile {
	zdotdir := os.Getenv("ZDOTDIR")
	if zdotdir == "" {
		zdotdir = home
	}
	files := []historyFile{
		{filepath.Join(zdotdir, ".zsh_history"), "zsh"},
		{filepath.Join(home, ".zsh_history"), "zsh"},
		{filepath.Join(home, ".zhistory"), "zsh"},
		{filepath.Join(home, ".histfile"), "zsh"}, // what zsh's own setup offers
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
		path, err := filepath.EvalSymlinks(file.path)
		if err == nil && !seen[path] {
			seen[path] = true
			unique = append(unique, file)
		}
	}
	return unique
}

// readHistory returns the commands in the history files.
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
	lines := strings.Split(content, "\n")
	var commands []string
	if slices.ContainsFunc(lines, bashHistoryTime.MatchString) {
		// Everything between two times is one command.
		var command []string
		for _, line := range append(lines, "#0") {
			if !bashHistoryTime.MatchString(line) {
				command = append(command, line)
				continue
			}
			if len(command) > 0 {
				commands = append(commands, strings.Join(command, "\n"))
			}
			command = nil
		}
		return commands
	}

	for i := 0; i < len(lines); {
		n := commandLines(lines[i:])
		commands = append(commands, strings.Join(lines[i:i+n], "\n"))
		i += n
	}
	return commands
}

// heredoc matches the start of text that a command reads from the next lines.
var heredoc = regexp.MustCompile(`<<-?\s*(?:'(\w+)'|"(\w+)"|\\?(\w+))`)

// commandLines returns how many lines the command at the start of lines takes,
// going by quotes and heredocs that end on a later line. A mistake can look like
// that too, so it does not search far.
func commandLines(lines []string) int {
	lines = lines[:min(len(lines), 100)]
	if m := heredoc.FindStringSubmatch(lines[0]); m != nil {
		for i, line := range lines[1:] {
			if strings.TrimLeft(line, "\t") == m[1]+m[2]+m[3] {
				return i + 2
			}
		}
		return 1
	}
	for i := range lines {
		if _, _, ok := splitRaw(strings.Join(lines[:i+1], "\n")); ok {
			return i + 1
		}
	}
	return 1
}
