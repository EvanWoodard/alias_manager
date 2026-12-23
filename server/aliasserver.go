package server

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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
	case "version":
		a.writeToUser("alias_manager " + Version())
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
		return errors.New("nothing changed. To skip the question, put --force right after the command")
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

// savedFile holds a checksum of the alias file as this program last saved it.
func (a *aliasServer) savedFile() string {
	return a.aliasFile() + ".saved"
}

func (a *aliasServer) readAliasFile() (string, error) {
	content, err := os.ReadFile(a.aliasFile())
	if errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("your alias file is missing. Run alias_manager again to create a new one")
	}
	if err != nil {
		return "", fmt.Errorf("could not read your alias file: %w", err)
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
	defer a.lock()()
	before, err := a.readAliasFile()
	if err != nil {
		return err
	}
	entries, err := change(parseAliasFile(before))
	if err != nil {
		return err
	}
	if after := formatAliasFile(entries); after != before {
		if err := a.replaceAliases(before, after); err != nil {
			return err
		}
	}
	a.setAliases(entries)
	return nil
}

// lock makes other copies of this program wait until the function it returns is
// called, so that two saves at the same time both count. On the few file systems
// that cannot lock, saving goes on without.
func (a *aliasServer) lock() (unlock func()) {
	dir, err := os.Open(a.path)
	if err != nil {
		return func() {}
	}
	syscall.Flock(int(dir.Fd()), syscall.LOCK_EX)
	return func() { dir.Close() }
}

// replaceAliases writes the alias file, and makes before the version that undo
// goes back to. If it fails, both files are as they were.
func (a *aliasServer) replaceAliases(before, after string) error {
	info, err := os.Stat(a.aliasFile())
	if err != nil {
		return err
	}
	// The copies are as private as the alias file, which can hold secrets.
	mode := info.Mode().Perm()

	backup, err := stageFile(a.previousFile(), before, mode)
	if err != nil {
		return fmt.Errorf("nothing changed, because the current aliases could not be backed up: %w", err)
	}
	defer os.Remove(backup)
	if err := replaceFile(a.aliasFile(), after, mode); err != nil {
		return fmt.Errorf("could not save the aliases: %w", err)
	}
	if err := os.Rename(backup, a.previousFile()); err != nil {
		return fmt.Errorf("the aliases are saved, but undo cannot take this back: %w", err)
	}
	// Without this, undo only asks a question that it could have skipped.
	os.WriteFile(a.savedFile(), []byte(checksum(after)), 0600)
	return nil
}

// editedByHand reports whether content is not what this program saved last.
func (a *aliasServer) editedByHand(content string) bool {
	saved, err := os.ReadFile(a.savedFile())
	return err != nil || string(saved) != checksum(content)
}

func checksum(content string) string {
	return fmt.Sprintf("%x\n", sha256.Sum256([]byte(content)))
}

// replaceFile changes a file in one step, so that a full disk cannot leave half
// of it, and an open shell cannot read half of it.
func replaceFile(path, content string, mode fs.FileMode) error {
	// Replace the file that a link points to, not the link.
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	// Renaming would get around the protection of a read-only file.
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	file.Close()

	staged, err := stageFile(path, content, mode)
	if errors.Is(err, fs.ErrPermission) {
		// The file can be changed, but its folder cannot.
		return os.WriteFile(path, []byte(content), mode)
	}
	if err != nil {
		return err
	}
	err = os.Rename(staged, path)
	if err != nil {
		os.Remove(staged)
	}
	return err
}

// stageFile writes content to a new file next to path, ready to be renamed to it.
func stageFile(path, content string, mode fs.FileMode) (staged string, err error) {
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return "", err
	}
	_, err = file.WriteString(content)
	if err == nil {
		err = file.Chmod(mode)
	}
	if err = errors.Join(err, file.Close()); err != nil {
		os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

// setupReloadScripts writes the scripts that open shells use to pick up saved
// aliases. They are updated on every start so that shells get the current version.
func (a *aliasServer) setupReloadScripts() {
	for name, script := range map[string]string{reloadFile: ReloadScript, bashReloadFile: BashReloadScript} {
		path := filepath.Join(a.path, name)
		if current, err := os.ReadFile(path); err == nil && string(current) == script {
			continue
		}
		err := os.WriteFile(path, []byte(script), 0644)
		if err != nil {
			complain(fmt.Errorf("could not write the reload script, open shells will not pick up changes: %w", err))
		}
	}
}

func (a *aliasServer) setupAliasFile() {
	err := os.MkdirAll(a.path, os.ModePerm)
	if err != nil {
		complain(fmt.Errorf("could not create the folder for your aliases: %w", err))
		os.Exit(1)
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
	notify("Created your alias file with a few starter aliases. Use \"list\" to see them")
}

func (a *aliasServer) log(msg string) {
	fmt.Printf("AL: %s\n", msg)
}

func (a *aliasServer) writeToUser(msg string) {
	fmt.Printf("%s\n", msg)
}

func (a *aliasServer) promptUser(msg string) {
	fmt.Printf("%s ", msg)
}

// notify tells the user something apart from normal output, so that a list can be
// piped to another command without it.
func notify(msg string) {
	fmt.Fprintf(os.Stderr, "AL: %s\n", msg)
}

func complain(err error) {
	notify(err.Error())
}
