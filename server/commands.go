package server

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

// Help lists the commands.
const Help = `Usage: alias_manager [command]
Without a command, AL opens a prompt where you can type the same commands.

  new NAME COMMAND       create an alias, as in: new gs "git status"
  edit NAME [COMMAND]    change what an alias runs
  rename NAME NEW-NAME   give an alias another name
  remove NAME...         remove aliases
  list                   show all aliases
  search TEXT            show the aliases that contain some text
  undo                   take back the last change
  suggest                find long commands you type often, and offer short names
  setup zsh|bash         load your aliases in another shell too
  version                show which version this is
  help                   show this list
  exit                   leave the prompt

AL asks for a name or command that you leave out. Short forms: n (new), e (edit),
mv (rename), r (remove), l (list), s (search), u (undo), h (help), q (exit).

Options go in front of the name:
  --force, -f   do not ask before replacing an alias or hiding a command; also
                for undo, if you edited the alias file by hand
  -g            a zsh global alias, which works anywhere in a command
  -s            a zsh suffix alias, which opens files that end in the name
`

// chooseTarget takes the alias that a command works on from its arguments, or
// asks for it.
func (a *aliasServer) chooseTarget(args *arguments, question string) (target, error) {
	t, err := args.target()
	if err != nil || t.name != "" {
		return t, err
	}
	answer, err := a.ask(question)
	if err != nil {
		return t, err
	}
	return t, t.setName(answer)
}

func (a *aliasServer) newCmd(args *arguments) error {
	t, err := a.chooseTarget(args, "New alias name:")
	if err != nil {
		return err
	}
	value, given := args.rest()

	entries, err := a.readEntries()
	if err != nil {
		return err
	}
	current, exists := findTaken(entries, t.name)
	same := exists && given && current.name == t.name && current.value == value
	if exists && !same && !t.force {
		if err := a.confirmReplace(current); err != nil {
			return err
		}
	}
	if !given {
		if value, err = a.ask("Command to run:"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(value) == "" {
		return errors.New("nothing changed, because an alias needs a command to run")
	}
	if !exists && !t.force {
		if err := a.confirmHide(entries, t.name, value); err != nil {
			return err
		}
	}

	// Also if it is the same, because saving repairs what old versions wrote.
	if err := a.createAlias(t.name, value); err != nil {
		return err
	}
	switch {
	case same:
		a.log(fmt.Sprintf("%s already runs %s", t.name, value))
	case exists:
		a.log(fmt.Sprintf("Replaced %s: %s", t.name, value))
	default:
		a.log(fmt.Sprintf("Created %s: %s", t.name, value))
	}
	return nil
}

func (a *aliasServer) confirmReplace(current entry) error {
	return a.confirm(fmt.Sprintf("%s already runs %s. Replace it?", current.name, current.value))
}

// confirmHide asks before an alias takes the place of a command.
func (a *aliasServer) confirmHide(entries []entry, name, value string) error {
	hidden := hiddenCommand(name, value)
	if functionNames(entries)[strings.TrimPrefix(name, "-g ")] {
		hidden = fmt.Sprintf("%s is a function in your alias file", name)
	}
	if hidden == "" {
		return nil
	}
	return a.confirm(hidden + ", and this alias would hide it. Use the name anyway?")
}

// createAlias saves an alias, replacing any that has the name already.
func (a *aliasServer) createAlias(name, fn string) error {
	name, err := normalizeName(name)
	if err != nil {
		return err
	}
	return a.save(func(entries []entry) ([]entry, error) {
		if other := sameTable(name); other != "" {
			entries, _ = deleteAlias(entries, other)
		}
		return setAlias(entries, name, fn), nil
	})
}

func (a *aliasServer) editCmd(args *arguments) error {
	t, err := a.chooseTarget(args, "Alias to edit:")
	if err != nil {
		return err
	}
	entries, err := a.readEntries()
	if err != nil {
		return err
	}
	current, exists := findAlias(entries, t.name)
	if !exists {
		return errNoAlias(t.name)
	}

	value, given := args.rest()
	if !given {
		if isFilledIn(current) {
			return fmt.Errorf("%s has a part that your shell fills in when it starts, and editing it here would lose that. Change it in %s", t.name, a.aliasFile())
		}
		if value, err = a.askEdit(t.name, current.value); err != nil {
			return err
		}
	}
	if strings.TrimSpace(value) == "" {
		return errors.New("nothing changed, because an alias needs a command to run. Use remove to take it away")
	}
	if err := a.createAlias(t.name, value); err != nil {
		return err
	}
	if value == current.value {
		a.log(fmt.Sprintf("%s is unchanged", t.name))
	} else {
		a.log(fmt.Sprintf("Changed %s: %s", t.name, value))
	}
	return nil
}

// askEdit lets the user change the command of an alias without typing all of it.
func (a *aliasServer) askEdit(name, current string) (string, error) {
	if a.editLine != nil {
		value, err := a.editLine(name+":", current)
		if !errors.Is(err, errNoLineEditor) {
			return value, err
		}
	}
	a.writeToUser(fmt.Sprintf("%s runs %s", name, current))
	return a.ask("New command:")
}

func (a *aliasServer) renameCmd(args *arguments) error {
	from, err := a.chooseTarget(args, "Alias to rename:")
	if err != nil {
		return err
	}
	entries, err := a.readEntries()
	if err != nil {
		return err
	}
	current, exists := findAlias(entries, from.name)
	if !exists {
		return errNoAlias(from.name)
	}

	to, err := a.chooseTarget(args, "New name:")
	if err != nil {
		return err
	}
	if err := args.none("rename"); err != nil {
		return err
	}
	// A global alias stays one, unless the new name says otherwise.
	if kind := aliasKind(from.name); aliasKind(to.name) == "" {
		to.name = kind + to.name
	}
	if to.name == from.name {
		a.log(fmt.Sprintf("%s already has that name", from.name))
		return nil
	}

	if !from.force && !to.force {
		if taken, ok := findTaken(entries, to.name); ok && taken.name != from.name {
			err = a.confirmReplace(taken)
		} else {
			err = a.confirmHide(entries, to.name, current.value)
		}
		if err != nil {
			return err
		}
	}

	err = a.save(func(entries []entry) ([]entry, error) {
		entries, found := renameAlias(entries, from.name, to.name)
		if !found {
			return nil, errNoAlias(from.name)
		}
		return entries, nil
	})
	if err != nil {
		return err
	}
	a.log(fmt.Sprintf("Renamed %s to %s", from.name, to.name))
	return nil
}

func (a *aliasServer) removeCmd(args *arguments) error {
	t, err := a.chooseTarget(args, "Alias to remove:")
	if err != nil {
		return err
	}
	var names []string
	for t.name != "" {
		if !slices.Contains(names, t.name) {
			names = append(names, t.name)
		}
		if t, err = args.target(); err != nil {
			return err
		}
	}
	return a.removeAliases(names)
}

func (a *aliasServer) removeAlias(alias string) error {
	name, err := normalizeName(alias)
	if err != nil {
		return err
	}
	return a.removeAliases([]string{name})
}

// removeAliases removes all of the aliases in one save, or none of them if one
// does not exist.
func (a *aliasServer) removeAliases(names []string) error {
	removed := make(map[string]string)
	err := a.save(func(entries []entry) ([]entry, error) {
		removed = aliasMap(entries)
		for _, name := range names {
			if _, ok := removed[name]; !ok {
				return nil, errNoAlias(name)
			}
			entries, _ = deleteAlias(entries, name)
		}
		return entries, nil
	})
	if err != nil {
		return err
	}
	for _, name := range names {
		a.log(fmt.Sprintf("Removed %s: %s", name, removed[name]))
	}
	return nil
}

func (a *aliasServer) listCmd(args *arguments) error {
	if err := args.none("list"); err != nil {
		return fmt.Errorf("%w. To filter the list, use search", err)
	}
	return a.showAliases("")
}

func (a *aliasServer) searchCmd(args *arguments) error {
	text, ok := args.rest()
	if !ok {
		var err error
		if text, err = a.ask("Search for:"); err != nil {
			return err
		}
	}
	return a.showAliases(text)
}

// showAliases prints the aliases whose name or command contains text.
func (a *aliasServer) showAliases(text string) error {
	entries, err := a.readEntries()
	if err != nil {
		return err
	}
	a.setAliases(entries)

	var names []string
	for name, value := range a.aliases {
		if containsFold(name, text) || containsFold(value, text) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		if text == "" {
			a.log("You have no aliases yet. Create one with \"new\"")
			return nil
		}
		return fmt.Errorf("no alias contains %q", text)
	}

	width := 0
	for _, name := range names {
		width = max(width, utf8.RuneCountInString(name))
	}
	for _, name := range sortNames(names) {
		// Later lines of a command go under its first one.
		value := strings.ReplaceAll(a.aliases[name], "\n", "\n"+strings.Repeat(" ", width+2))
		a.writeToUser(fmt.Sprintf("%-*s  %s", width, name, value))
	}
	return nil
}

func containsFold(s, text string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(text))
}

// sortNames sorts names alphabetically, whatever their case.
func sortNames(names []string) []string {
	slices.SortFunc(names, func(x, y string) int {
		return cmp.Or(strings.Compare(strings.ToLower(x), strings.ToLower(y)), strings.Compare(x, y))
	})
	return names
}

// undoCmd swaps the alias file with the version before the last save, so that a
// second undo goes forward again.
func (a *aliasServer) undoCmd(args *arguments) error {
	option, _ := args.next()
	force := option == "--force" || option == "-f"
	if option != "" && !force {
		return fmt.Errorf("undo does not take %q. It takes back the last change", option)
	}
	if err := args.none("undo"); err != nil {
		return err
	}
	previous, err := os.ReadFile(a.previousFile())
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("there is no change to undo yet")
	}
	if err != nil {
		return fmt.Errorf("could not read the previous aliases: %w", err)
	}
	current, err := a.readAliasFile()
	if err != nil {
		return err
	}

	if a.editedByHand(current) && !force {
		if err := a.confirm("Your alias file was edited by hand after the last change, and undo would take that back too. Go ahead?"); err != nil {
			return err
		}
	}
	defer a.lock()()
	if err := a.replaceAliases(current, string(previous)); err != nil {
		return err
	}

	before := aliasMap(parseAliasFile(current))
	a.setAliases(parseAliasFile(string(previous)))
	a.log("Undid the last change. To bring it back, undo again")
	for _, line := range differences(before, a.aliases) {
		a.writeToUser("  " + line)
	}
	return nil
}

// differences describes how the aliases changed.
func differences(before, after map[string]string) []string {
	var names []string
	for name, value := range before {
		if now, ok := after[name]; !ok || now != value {
			names = append(names, name)
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			names = append(names, name)
		}
	}

	var lines []string
	for _, name := range sortNames(names) {
		now, ok := after[name]
		if ok {
			lines = append(lines, fmt.Sprintf("%s runs %s", name, now))
		} else {
			lines = append(lines, fmt.Sprintf("%s is gone", name))
		}
	}
	return lines
}

func (a *aliasServer) setupCmd(args *arguments) error {
	shell, _ := args.next()
	if err := args.none("setup"); err != nil {
		return err
	}
	if shell != "zsh" && shell != "bash" {
		return errors.New("setup needs the name of a shell: zsh or bash")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if err := setupShell(home, shell); err != nil {
		return err
	}
	a.log(fmt.Sprintf("%s loads your aliases", shell))
	return nil
}

func errNoAlias(name string) error {
	return fmt.Errorf("could not find an alias named %s", name)
}
