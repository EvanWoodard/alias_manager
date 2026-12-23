package server

import (
	"fmt"
	"regexp"
	"strings"
)

// arguments are the words after a command. They come either from the user's
// shell, which has already split them and removed quotes, or from a line typed
// at AL's own prompt, which is kept whole so that a command can be taken from it
// exactly as typed.
type arguments struct {
	words   []string
	line    string
	isTyped bool // line is used, not words
}

func shellArguments(words []string) *arguments {
	return &arguments{words: words}
}

func typedArguments(line string) *arguments {
	return &arguments{line: line, isTyped: true}
}

// next takes the next word. ok is false once there are none left.
func (g *arguments) next() (word string, ok bool) {
	if !g.isTyped {
		if len(g.words) == 0 {
			return "", false
		}
		word, g.words = g.words[0], g.words[1:]
		return word, true
	}

	g.line = strings.TrimSpace(g.line)
	if g.line == "" {
		return "", false
	}
	end := len(quotedPrefix.FindString(g.line))
	if space := strings.IndexAny(g.line[end:], " \t"); space >= 0 {
		end += space
	} else {
		end = len(g.line)
	}
	word, g.line = g.line[:end], g.line[end:]
	return unquote(word), true
}

// rest takes everything that is left as a single command. ok is false if there
// is nothing left.
func (g *arguments) rest() (command string, ok bool) {
	if g.isTyped {
		line := strings.TrimSpace(g.line)
		g.line = ""
		return unquote(line), line != ""
	}

	words := g.words
	g.words = nil
	switch len(words) {
	case 0:
		return "", false
	case 1:
		return words[0], true
	}
	// The shell removed the quotes from each word, so put back the ones that the
	// command needs to mean the same thing again.
	quoted := make([]string, len(words))
	variables := true
	for i, word := range words {
		variables = variables && isAssignment(word)
		switch {
		case plainWord.MatchString(word):
			quoted[i] = word
		case variables:
			// Quotes around the name would make it a command.
			name, value, _ := strings.Cut(word, "=")
			quoted[i] = name + "=" + quote(value)
		default:
			quoted[i] = quote(word)
		}
	}
	return strings.Join(quoted, " "), true
}

// none reports an error if there is anything left.
func (g *arguments) none(command string) error {
	if extra, ok := g.rest(); ok {
		return fmt.Errorf("%s does not take %q", command, extra)
	}
	return nil
}

var (
	// plainWord matches words that mean the same with and without quotes, and
	// words of the shell's own grammar, which quotes would turn into commands.
	plainWord = regexp.MustCompile(`^([A-Za-z0-9_@%+:,./-][A-Za-z0-9_@%+:,./=-]*|!|\[\[?|\]\]?)$`)

	quotedPrefix = regexp.MustCompile(`^('[^']*'|"([^"\\]|\\.)*")`)
)

// unquote removes the quotes from text that is one quoted word. Anything else is
// returned as it is.
func unquote(text string) string {
	if !strings.HasPrefix(text, "'") && !strings.HasPrefix(text, `"`) {
		return text
	}
	words, comment, err := splitWords(text)
	if err != nil || comment != "" || len(words) != 1 {
		return text
	}
	return words[0]
}

// target is the alias that a command works on.
type target struct {
	name  string // empty if it was left out
	kind  string // "-g " or "-s " if that was given
	force bool
}

func (t *target) setName(name string) (err error) {
	if strings.TrimSpace(name) == "" {
		return errInvalidName
	}
	t.name, err = normalizeName(t.kind + name)
	return err
}

// target takes an alias name and the options in front of it.
func (g *arguments) target() (target, error) {
	var t target
	for {
		word, ok := g.next()
		if !ok {
			return t, nil
		}
		switch word {
		case "-f", "--force":
			t.force = true
			continue
		case "-g", "-s":
			t.kind = word + " "
			continue
		case "--":
			if word, ok = g.next(); !ok {
				return t, nil
			}
		default:
			if len(word) > 1 && word[0] == '-' && !strings.Contains(word, " ") {
				return t, fmt.Errorf("unknown option %s (put -- in front of a name that starts with -)", word)
			}
		}
		return t, t.setName(word)
	}
}
