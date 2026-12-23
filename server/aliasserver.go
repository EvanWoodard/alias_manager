package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type CliServer interface {
	Shutdown(context.Context)
	Run(context.Context)
	RunCmd(ctx context.Context, args ...string) error
}

type aliasServer struct {
	input   *bufio.Reader
	aliases map[string]string
	path    string
	file    string

	// editLine lets the user change text in place, or returns errNoLineEditor.
	// Without one, the text has to be typed again.
	editLine func(label, text string) (string, error)
}

func New(path, aliasFile string) CliServer {
	as := aliasServer{
		path:     path,
		file:     aliasFile,
		editLine: editLine,
	}
	as.Setup()
	return &as
}

func (a *aliasServer) Setup() {
	a.aliases = make(map[string]string)
	a.setupAliasFile()
	a.setupReloadScripts()
	a.checkAliases()
	a.input = bufio.NewReader(os.Stdin)
}

func (a *aliasServer) Shutdown(ctx context.Context) {
	a.log("Shutting down...")
	os.Exit(0)
}

func (a *aliasServer) Run(ctx context.Context) {
	a.writeToUser("Hi! I'm your alias manager. You can call me AL! Type \"help\" to see what I can do.")
	a.writeToUser("")
	a.writeToUser("Alias Shell")
	a.writeToUser("---------------------")

	for {
		select {
		case <-ctx.Done():
			return
		default:
			a.promptUser("->")
			line, ok := a.readLine()
			if !ok {
				// End of input (Ctrl+D): finish the prompt line, then leave like "exit" does
				a.writeToUser("")
				a.RunCmd(ctx, "exit")
				return
			}

			args := typedArguments(line)
			if cmd, ok := args.next(); ok {
				a.runCmd(ctx, cmd, args)
			}
		}
	}
}

// RunCmd runs one command, given as the words that the user's shell split it
// into. The user has already been told about an error that it returns.
func (a *aliasServer) RunCmd(ctx context.Context, args ...string) error {
	if len(args) == 0 {
		return nil
	}
	return a.runCmd(ctx, args[0], shellArguments(args[1:]))
}

func (a *aliasServer) runCmd(ctx context.Context, cmd string, args *arguments) error {
	var err error
	switch cmd {
	case "new", "create", "n":
		err = a.newCmd(args)
	case "edit", "e":
		err = a.editCmd(args)
	case "rename", "mv":
		err = a.renameCmd(args)
	case "remove", "r":
		err = a.removeCmd(args)
	case "list", "l":
		err = a.listCmd(args)
	case "search", "find", "s":
		err = a.searchCmd(args)
	case "undo", "u":
		err = a.undoCmd(args)
	case "suggest":
		err = a.suggestCmd(args)
	case "setup":
		err = a.setupCmd(args)
	case "exit", "close", "q":
		a.log("Bye")
		a.Shutdown(ctx)
	case "hi", "hello":
		a.log("hello, Yourself")
	case "help", "h":
		a.writeToUser(strings.TrimSuffix(Help, "\n"))
	default:
		err = fmt.Errorf("unknown command: %s. Type \"help\" to see what I can do", cmd)
	}
	if err != nil {
		complain(err)
	}
	return err
}

// readLine returns the next line of input. ok is false once there is nothing left
// to read. A last line without a newline still counts as a line.
func (a *aliasServer) readLine() (line string, ok bool) {
	text, err := a.input.ReadString('\n')
	if err != nil && text == "" {
		return "", false
	}

	return strings.TrimSuffix(text, "\n"), true
}

// errNotAnswered is for when input ends partway through a command's questions.
var errNotAnswered = errors.New("no input, nothing changed")

// ask returns the user's answer to a question.
func (a *aliasServer) ask(question string) (string, error) {
	a.promptUser(question)
	answer, ok := a.readLine()
	if !ok {
		a.writeToUser("")
		return "", errNotAnswered
	}
	return answer, nil
}

// confirm asks a question that only a clear yes agrees to, and returns an error
// for any other answer.
func (a *aliasServer) confirm(question string) error {
	answer, err := a.ask(question + " [y/N]")
	if err != nil {
		return errors.New("nothing changed. Put --force in front of the name to skip the question")
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return errors.New("nothing changed")
}

func (a *aliasServer) checkAliases() {
	entries, err := a.readEntries()
	if err != nil {
		complain(err)
		return
	}
	a.setAliases(entries)
}

func (a *aliasServer) setAliases(entries []entry) {
	a.aliases = aliasMap(entries)
}

func aliasMap(entries []entry) map[string]string {
	aliases := make(map[string]string)
	for _, e := range entries {
		if e.name != "" {
			aliases[e.name] = e.value
		}
	}
	return aliases
}

func (a *aliasServer) aliasFile() string {
	return filepath.Join(a.path, a.file)
}

// previousFile is where the alias file is kept as it was before the last save.
func (a *aliasServer) previousFile() string {
	return a.aliasFile() + ".previous"
}

func (a *aliasServer) readAliasFile() (string, error) {
	content, err := os.ReadFile(a.aliasFile())
	if errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("could not find the alias list file. Restart the alias server to re-initialize it")
	}
	if err != nil {
		return "", fmt.Errorf("could not read the alias list file: %w", err)
	}
	return string(content), nil
}

// readEntries reads the alias file fresh each time, so that edits made by hand
// since the last read are kept.
func (a *aliasServer) readEntries() ([]entry, error) {
	content, err := a.readAliasFile()
	if err != nil {
		return nil, err
	}
	return parseAliasFile(content), nil
}

// save changes the alias file, and keeps the version before it for undo.
func (a *aliasServer) save(change func([]entry) ([]entry, error)) error {
	before, err := a.readAliasFile()
	if err != nil {
		return err
	}
	entries, err := change(parseAliasFile(before))
	if err != nil {
		return err
	}
	after := formatAliasFile(entries)
	if after != before {
		if err := a.writePrevious(a.previousFile(), before); err != nil {
			return fmt.Errorf("nothing changed, because the current aliases could not be backed up: %w", err)
		}
		if err := a.writeAliasFile(after); err != nil {
			return err
		}
	}
	a.setAliases(entries)
	return nil
}

// writePrevious writes the file that undo goes back to. It is kept as private as
// the alias file, which can hold secrets.
func (a *aliasServer) writePrevious(path, content string) error {
	mode := fs.FileMode(0600)
	if info, err := os.Stat(a.aliasFile()); err == nil {
		mode = info.Mode().Perm()
	}
	// Start afresh, because writing to a file that exists keeps its permissions.
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.WriteFile(path, []byte(content), mode)
}

func (a *aliasServer) writeAliasFile(content string) error {
	err := os.WriteFile(a.aliasFile(), []byte(content), 0644)
	if err != nil {
		return fmt.Errorf("could not save the aliases: %w", err)
	}
	return nil
}

// setupReloadScripts writes the scripts that open shells use to pick up saved
// aliases. They are rewritten on every start so that shells get the current version.
func (a *aliasServer) setupReloadScripts() {
	for name, script := range map[string]string{reloadFile: ReloadScript, bashReloadFile: BashReloadScript} {
		err := os.WriteFile(filepath.Join(a.path, name), []byte(script), 0644)
		if err != nil {
			complain(fmt.Errorf("could not write the reload script, open shells will not pick up changes: %w", err))
		}
	}
}

func (a *aliasServer) setupAliasFile() {
	err := os.MkdirAll(a.path, os.ModePerm)
	if err != nil {
		complain(err)
		return
	}

	_, err = os.Stat(a.aliasFile())
	if !errors.Is(err, fs.ErrNotExist) {
		return
	}
	err = os.WriteFile(a.aliasFile(), []byte(DefaultAliases), 0644)
	if err != nil {
		complain(fmt.Errorf("could not create the alias file: %w", err))
		os.Exit(1)
	}
	a.log("Created your alias file with a few starter aliases. Type \"list\" to see them")
}

func (a *aliasServer) log(msg string) {
	say(msg)
}

func (a *aliasServer) writeToUser(msg string) {
	fmt.Printf("%s\n", msg)
}

func (a *aliasServer) promptUser(msg string) {
	fmt.Printf("%s ", msg)
}

func say(msg string) {
	fmt.Printf("AL: %s\n", msg)
}

// complain reports a problem apart from normal output, so that a list can be
// piped to another command without it.
func complain(err error) {
	fmt.Fprintf(os.Stderr, "AL: %v\n", err)
}
