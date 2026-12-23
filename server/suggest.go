package server

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxSuggestions = 5
	minUses        = 3  // times a command was typed
	minLength      = 8  // characters in a command
	minSaved       = 30 // characters that an alias would have saved in total
)

// suggestion is a short name for the start of commands that were typed often.
type suggestion struct {
	name    string
	command string
	uses    int
}

// suggestCmd offers aliases for commands in the shell history. The history is
// only read here, and nothing from it leaves this computer.
func (a *aliasServer) suggestCmd(args *arguments) error {
	if err := args.none("suggest"); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	entries, err := a.readEntries()
	if err != nil {
		return err
	}
	a.setAliases(entries)

	history := readHistory(historyFiles(home))
	if len(history) == 0 {
		return errors.New("could not find any shell history to look at")
	}
	suggestions := suggestAliases(history, a.aliases)
	if len(suggestions) == 0 {
		a.log("Nothing to suggest: no long command without an alias shows up often in your shell history")
		return nil
	}

	a.log("You type these often. I only looked at the shell history on this computer")
	nameWidth, commandWidth := 0, 0
	for _, s := range suggestions {
		nameWidth = max(nameWidth, len(s.name))
		commandWidth = max(commandWidth, utf8.RuneCountInString(s.command))
	}
	for i, s := range suggestions {
		a.writeToUser(fmt.Sprintf("  %d  %-*s  %-*s  %d times", i+1, nameWidth, s.name, commandWidth, s.command, s.uses))
	}

	answer, err := a.ask("Which ones should I create? Type their numbers, \"all\", or nothing for none:")
	if err != nil {
		return err
	}
	chosen, err := chooseSuggestions(suggestions, answer)
	if err != nil {
		return err
	}
	if len(chosen) == 0 {
		a.log("OK, nothing changed")
		return nil
	}
	err = a.save(func(entries []entry) ([]entry, error) {
		for _, s := range chosen {
			entries = setAlias(entries, s.name, s.command)
		}
		return entries, nil
	})
	if err != nil {
		return err
	}
	for _, s := range chosen {
		a.log(fmt.Sprintf("Created %s: %s", s.name, s.command))
	}
	return nil
}

// chooseSuggestions reads an answer such as "1 3" or "all".
func chooseSuggestions(suggestions []suggestion, answer string) ([]suggestion, error) {
	fields := strings.FieldsFunc(strings.ToLower(answer), func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
	if len(fields) == 1 && fields[0] == "all" {
		return suggestions, nil
	}
	if len(fields) == 1 && (fields[0] == "none" || fields[0] == "n" || fields[0] == "no") {
		return nil, nil
	}
	var chosen []suggestion
	for _, field := range fields {
		n, err := strconv.Atoi(field)
		if err != nil || n < 1 || n > len(suggestions) {
			return nil, fmt.Errorf("nothing changed, because %q is not one of the numbers", field)
		}
		if !slices.Contains(chosen, suggestions[n-1]) {
			chosen = append(chosen, suggestions[n-1])
		}
	}
	return chosen, nil
}

// typedCommand is a command from the history.
type typedCommand struct {
	text  string
	uses  int
	saved int // characters that the best alias for it saves each time
}

// suggestAliases picks the commands for which an alias would have saved the most
// typing. Most commands are typed with something different at the end each time,
// so it looks at how they start too: "git commit -m" is worth an alias even if no
// message was used twice.
func suggestAliases(history []string, aliases map[string]string) []suggestion {
	var commands []*typedCommand
	byText := make(map[string]*typedCommand)
	starts := make(map[string][]*typedCommand)
	for _, line := range history {
		options := aliasable(line)
		if len(options) == 0 {
			continue
		}
		text := options[len(options)-1]
		if c := byText[text]; c != nil {
			c.uses++
			continue
		}
		c := &typedCommand{text: text, uses: 1}
		byText[text] = c
		commands = append(commands, c)
		for _, start := range options {
			if len(start) >= minLength {
				starts[start] = append(starts[start], c)
			}
		}
	}

	taken := make(map[string]bool)
	for name, value := range aliases {
		taken[strings.TrimPrefix(name, "-g ")] = true
		if aliasKind(name) != "" {
			continue
		}
		for _, c := range commands {
			if c.text == value || strings.HasPrefix(c.text, value+" ") {
				c.saved = max(c.saved, len(value)-len(name))
			}
		}
	}

	var suggestions []suggestion
	for len(suggestions) < maxSuggestions {
		best, mostSaved := suggestion{}, minSaved-1
		for start, typed := range starts {
			length := len(start) - len(initials(start))
			uses, saved := 0, 0
			for _, c := range typed {
				if length > c.saved {
					uses += c.uses
					saved += c.uses * (length - c.saved)
				}
			}
			if uses < minUses || saved < mostSaved || saved == mostSaved && start >= best.command {
				continue
			}
			best, mostSaved = suggestion{command: start, uses: uses}, saved
		}
		if best.command == "" {
			break
		}
		typed := starts[best.command]
		delete(starts, best.command)

		best.name = freeName(best.command, taken)
		if best.name == "" {
			continue
		}
		taken[best.name] = true
		for _, c := range typed {
			c.saved = max(c.saved, len(best.command)-len(best.name))
		}
		suggestions = append(suggestions, best)
	}
	return suggestions
}

var (
	// looksSecret matches commands that may hold a password or key, which should
	// not be copied to another file.
	looksSecret = regexp.MustCompile(`(?i)pass|secret|token|api.?key|credential|authorization|bearer|\s(-u|--user)[ =]?\S+:\S|mysql.*\s-p\S|://[^/\s]*:[^/\s]*@`)

	// notWorthNaming matches commands that should not get a short name: the ones
	// that delete files, where a slip does harm, and the ones about aliases.
	notWorthNaming = regexp.MustCompile(`^(sudo )?(rm|dd|mkfs\S*|(\S*/)?alias_manager|alias|unalias)( |$)`)
)

// aliasable returns the beginnings of a command that an alias could stand for,
// shortest first. The last one is the whole command.
func aliasable(line string) []string {
	line = strings.TrimSpace(line)
	if strings.Contains(line, "\n") || looksSecret.MatchString(line) || !utf8.ValidString(line) {
		return nil
	}
	words, plain, ok := splitRaw(line)
	if !ok || len(words) < 2 || isAssignment(words[0]) || strings.ContainsAny(words[0], "(){}[]#!") || shellGrammar[words[0]] {
		return nil
	}
	text := strings.Join(words, " ")
	if notWorthNaming.MatchString(text) {
		return nil
	}

	var options []string
	for i := 2; i < len(words) && i <= plain; i++ {
		options = append(options, strings.Join(words[:i], " "))
	}
	return append(options, text)
}

// shellGrammar are words that start something longer than a single command.
var shellGrammar = wordSet("case coproc for foreach function if repeat select until while")

// splitRaw splits a command at spaces outside quotes, and leaves the quotes in
// place. plain is the number of words before the first one with an operator, such
// as a pipe: up to there, a command can be cut off after any word. ok is false if
// a quote is not closed.
func splitRaw(line string) (words []string, plain int, ok bool) {
	start, plain := -1, -1
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == ' ' || c == '\t' {
			if start >= 0 {
				words = append(words, line[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
		switch {
		case c == '\\':
			i++
		case c == '\'' || c == '"':
			for i++; i < len(line) && line[i] != c; i++ {
				if c == '"' && line[i] == '\\' {
					i++
				}
			}
			if i >= len(line) {
				return nil, 0, false
			}
		case strings.IndexByte(";&|<>()`", c) >= 0 && plain < 0:
			plain = len(words)
		}
	}
	if start >= 0 {
		words = append(words, line[start:])
	}
	if plain < 0 {
		plain = len(words)
	}
	return words, plain, true
}

// initials makes a short name from the first letters of a command's words, as in
// gcm for "git commit -m".
func initials(command string) string {
	const maxLetters = 4
	name := ""
	for _, word := range strings.Fields(command) {
		if letters := plainLetters(word); letters != "" && len(name) < maxLetters {
			name += letters[:1]
		}
	}
	return name
}

// plainLetters returns the letters and digits of a word in lower case. Of a path
// it uses only the last part, which says the most.
func plainLetters(word string) string {
	word = strings.TrimRight(word, "/")
	word = word[strings.LastIndex(word, "/")+1:]
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(word))
}

// freeName returns a short name for a command that nothing else uses, or "" if
// it cannot find one.
func freeName(command string, taken map[string]bool) string {
	name := initials(command)
	if name == "" {
		return ""
	}
	names := []string{name}
	// Spell out more of the last word, as in gst for "git status".
	last := ""
	for _, word := range strings.Fields(command) {
		if letters := plainLetters(word); letters != "" {
			last = letters
		}
	}
	for i := 2; i <= min(len(last), 4); i++ {
		names = append(names, name+last[1:i])
	}
	for i := 2; i <= 9; i++ {
		names = append(names, name+strconv.Itoa(i))
	}
	for _, name := range names {
		if !taken[name] && hiddenCommand(name, command) == "" {
			return name
		}
	}
	return ""
}
