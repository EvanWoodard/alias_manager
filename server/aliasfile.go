package server

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// unquotedDefaults are the default aliases earlier versions wrote without
// quotes. zsh reads "alias ga=git add --all" as ga=git, so they are rewritten
// with quotes on the next save.
var unquotedDefaults = map[string]string{
	"alias ga=git add --all": "git add --all",
	"alias gc=git commit -m": "git commit -m",
	"alias gp=git push":      "git push",
}

// entry is a piece of the alias file. Entries with a name define exactly one
// alias; everything else (comments, functions, blank lines, alias lines too
// complex to manage) has no name and is always written back unchanged.
type entry struct {
	text    string // exact text, without the trailing newline
	name    string // alias name, prefixed with "-g " or "-s " for global and suffix aliases
	value   string
	comment string // trailing comment, including the whitespace before it
	repair  bool   // written unquoted or badly quoted by an earlier version
}

// parseAliasFile splits the file into entries. Joining their text with
// newlines gives back the original content.
func parseAliasFile(content string) []entry {
	lines := strings.Split(content, "\n")
	var entries []entry
	for i := 0; i < len(lines); {
		e, used := parseEntry(lines[i:])
		entries = append(entries, e)
		i += used
	}
	return entries
}

func formatAliasFile(entries []entry) string {
	texts := make([]string, len(entries))
	for i, e := range entries {
		if e.repair {
			e.text = formatAlias(e.name, e.value) + e.comment
		}
		texts[i] = e.text
	}
	return strings.Join(texts, "\n")
}

// parseEntry reads the entry at the start of lines and reports how many lines
// it covers.
func parseEntry(lines []string) (entry, int) {
	raw := entry{text: lines[0]}
	if !strings.HasPrefix(lines[0], "alias ") && !strings.HasPrefix(lines[0], "alias\t") {
		return raw, 1
	}
	if value, ok := unquotedDefaults[lines[0]]; ok {
		name, _, _ := strings.Cut(strings.TrimPrefix(lines[0], "alias "), "=")
		return entry{text: lines[0], name: name, value: value, repair: true}, 1
	}

	words, comment, err := splitWords(lines[0])
	if err == errUnterminated {
		if e, ok := parseBadlyQuoted(lines[0]); ok {
			return e, 1
		}
	}
	// A quoted value can continue on the following lines.
	used := 1
	text := lines[0]
	for err == errUnterminated && used < len(lines) {
		text += "\n" + lines[used]
		used++
		words, comment, err = splitWords(text)
	}
	if err != nil {
		return raw, 1
	}

	e, ok := aliasFromWords(words[1:])
	if !ok {
		return raw, 1
	}
	e.text = text
	e.comment = comment
	return e, used
}

// parseBadlyQuoted recovers a line such as alias x='it's', which earlier
// versions wrote by putting quotes around the command without escaping it.
func parseBadlyQuoted(line string) (entry, bool) {
	name, value, ok := strings.Cut(strings.TrimPrefix(line, "alias "), "='")
	// The two ways to write a quote inside quotes are signs of a proper line, whose
	// value goes on below.
	if !ok || !strings.HasSuffix(value, "'") || strings.Contains(value, `\'`) || strings.Contains(value, `'"'`) {
		return entry{}, false
	}
	name, err := normalizeName(name)
	if err != nil {
		return entry{}, false
	}
	return entry{text: line, name: name, value: strings.TrimSuffix(value, "'"), repair: true}, true
}

// aliasFromWords interprets the arguments of an alias command that defines a
// single alias.
func aliasFromWords(args []string) (entry, bool) {
	prefix := ""
	if len(args) > 1 && (args[0] == "-g" || args[0] == "-s") {
		prefix = args[0] + " "
		args = args[1:]
	}
	if len(args) > 1 && args[0] == "--" {
		args = args[1:]
	} else if len(args) > 0 && strings.HasPrefix(args[0], "-") {
		return entry{}, false
	}
	if len(args) != 1 {
		return entry{}, false
	}
	name, value, ok := strings.Cut(args[0], "=")
	if !ok || name == "" {
		return entry{}, false
	}
	return entry{name: prefix + name, value: value}, true
}

var (
	errUnterminated = errors.New("unterminated quote")
	errUnsupported  = errors.New("not a simple command")
)

// splitWords splits a simple command into words the way zsh does, removing
// quotes. Variables are left unexpanded. Anything beyond a single command with
// plain arguments is reported as errUnsupported.
func splitWords(s string) (words []string, comment string, err error) {
	var word strings.Builder
	inWord := false
	endWord := func() {
		if inWord {
			words = append(words, word.String())
			word.Reset()
			inWord = false
		}
	}

	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
			endWord()
			continue
		case c == '#' && !inWord:
			start := len(strings.TrimRight(s[:i], " \t"))
			if strings.Contains(s[i:], "\n") {
				return nil, "", errUnsupported
			}
			return words, s[start:], nil
		case strings.IndexByte("\n;&|<>()`", c) >= 0:
			return nil, "", errUnsupported
		case c == '$' && i+1 < len(s) && s[i+1] == '\'':
			return nil, "", errUnsupported
		}

		inWord = true
		switch c {
		case '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, "", errUnterminated
			}
			word.WriteString(s[i+1 : i+1+end])
			i += end + 1
		case '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\\\"$`\n", s[i+1]) >= 0 {
					i++
					if s[i] == '\n' {
						continue
					}
				}
				word.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, "", errUnterminated
			}
		case '\\':
			i++
			if i >= len(s) {
				return nil, "", errUnterminated
			}
			if s[i] != '\n' {
				word.WriteByte(s[i])
			}
		default:
			word.WriteByte(c)
		}
	}
	endWord()
	return words, "", nil
}

var errInvalidName = errors.New("an alias name cannot be empty or contain spaces or =")

// normalizeName checks an alias name typed by the user, which may start with
// -g or -s to define a global or suffix alias.
func normalizeName(name string) (string, error) {
	fields := strings.Fields(name)
	prefix := ""
	if len(fields) == 2 && (fields[0] == "-g" || fields[0] == "-s") {
		prefix = fields[0] + " "
		fields = fields[1:]
	}
	if len(fields) != 1 || strings.Contains(fields[0], "=") {
		return "", errInvalidName
	}
	return prefix + fields[0], nil
}

func formatAlias(name, value string) string {
	return formatAliasStart(name) + quote(value)
}

// formatAliasStart returns an alias command up to and including the =.
func formatAliasStart(name string) string {
	cmd := "alias "
	if strings.HasPrefix(name, "-g ") || strings.HasPrefix(name, "-s ") {
		cmd += name[:3]
		name = name[3:]
	}
	if strings.HasPrefix(name, "-") {
		cmd += "-- "
	}
	if strings.ContainsAny(name, "'\"\\`$;&|<>()*?[]{}#~^!") {
		name = quote(name)
	}
	return cmd + name + "="
}

// quote makes s a single literal word in zsh. A single quote cannot appear
// inside single quotes, so each one is written as '\”.
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// setAlias changes the last definition of name, which is the one zsh uses, or
// adds one at the end of the file.
func setAlias(entries []entry, name, value string) []entry {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].name == name {
			e := entries[i]
			// Writing it again could lose variables outside single quotes.
			if e.value == value {
				return entries
			}
			e.value = value
			e.text = formatAlias(name, value) + e.comment
			entries[i] = e
			return entries
		}
	}

	added := entry{text: formatAlias(name, value), name: name, value: value}
	// The last entry is empty when the file ends in a newline.
	if last := len(entries) - 1; last >= 0 && entries[last].text == "" {
		entries = entries[:last]
	}
	return append(entries, added, entry{})
}

// deleteAlias removes every definition of name and reports whether there was
// one.
func deleteAlias(entries []entry, name string) ([]entry, bool) {
	var kept []entry
	for _, e := range entries {
		if e.name != name {
			kept = append(kept, e)
		}
	}
	return kept, len(kept) < len(entries)
}

// findAlias returns the last definition of name, which is the one the shell uses.
func findAlias(entries []entry, name string) (e entry, ok bool) {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].name == name {
			return entries[i], true
		}
	}
	return entry{}, false
}

// findTaken returns the alias that has to make way for one called name, which can
// be of another kind.
func findTaken(entries []entry, name string) (e entry, ok bool) {
	if e, ok := findAlias(entries, name); ok {
		return e, true
	}
	if other := sameTable(name); other != "" {
		return findAlias(entries, other)
	}
	return entry{}, false
}

// renameAlias gives the alias a new name where it stands, replacing any alias
// that already has the new name.
func renameAlias(entries []entry, name, newName string) ([]entry, bool) {
	entries, _ = deleteAlias(entries, newName)
	if other := sameTable(newName); other != name {
		entries, _ = deleteAlias(entries, other)
	}
	var kept []entry
	found := false
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.name == name {
			// Earlier definitions had no effect, and would come back if they stayed.
			if found {
				continue
			}
			found = true
			e.text = renamedText(e, newName)
			e.name = newName
		}
		kept = append(kept, e)
	}
	slices.Reverse(kept)
	return kept, found
}

// renamedText returns the text of an alias with only the name changed, because
// the value can hold variables that have to stay outside single quotes.
func renamedText(e entry, newName string) string {
	start, value, _ := strings.Cut(e.text, "=")
	if _, _, err := splitWords(start); err != nil {
		// One pair of quotes goes around both, as in alias 'x=true'.
		return formatAlias(newName, e.value) + e.comment
	}
	return formatAliasStart(newName) + value
}

// isFilledIn reports whether the shell fills in part of the alias when it loads
// it, such as a variable in double quotes.
func isFilledIn(e entry) bool {
	quoted := false // in double quotes
	for i := 0; i < len(e.text); i++ {
		switch c := e.text[i]; {
		case c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case c == '\'' && !quoted:
			end := strings.IndexByte(e.text[i+1:], '\'')
			if end < 0 {
				return false
			}
			i += end + 1
		case c == '#' && !quoted && i > 0 && (e.text[i-1] == ' ' || e.text[i-1] == '\t'):
			return false
		case c == '$' || c == '`':
			return true
		}
	}
	return false
}

// sameTable returns the other name that zsh keeps in the same place: a regular
// and a global alias cannot have the same name. It is empty for suffix aliases.
func sameTable(name string) string {
	switch aliasKind(name) {
	case "-s ":
		return ""
	case "-g ":
		return strings.TrimPrefix(name, "-g ")
	}
	return "-g " + name
}

// functionStart matches the first line of a function.
var functionStart = regexp.MustCompile(`^\s*(?:function\s+([^\s(){}]+)|([^\s(){}=$'"]+)\s*\(\))`)

// functionNames returns the names of the functions in the file.
func functionNames(entries []entry) map[string]bool {
	names := make(map[string]bool)
	for _, e := range entries {
		if m := functionStart.FindStringSubmatch(e.text); e.name == "" && m != nil {
			names[m[1]+m[2]] = true
		}
	}
	return names
}

// aliasKind returns the "-g " or "-s " in front of a global or suffix alias name.
func aliasKind(name string) string {
	if strings.HasPrefix(name, "-g ") || strings.HasPrefix(name, "-s ") {
		return name[:3]
	}
	return ""
}
