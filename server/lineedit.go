package server

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
)

// errNoLineEditor means that the text has to be typed in full instead.
var errNoLineEditor = errors.New("cannot edit text here")

// noLineEditor is the exit status of the scripts below when they cannot be used.
const noLineEditor = 3

// lineEditors let the user change text in place with the editing keys of their
// shell. Each takes a label and the text, and writes the result to file 3.
var lineEditors = []struct {
	shell string
	args  []string
}{
	{"zsh", []string{"-f", "-c", `
		[[ -t 0 && -t 1 ]] && zmodload zsh/zle || exit 3
		trap 'exit 1' INT # vared puts the terminal back in order only if zsh lives on
		text="$2"
		vared -p "${1//\%/%%} " text && print -rn -- "$text" >&3`}},
	// bash can start with text already on the line since version 4. The one that
	// comes with macOS is older, but macOS also has zsh.
	{"bash", []string{"--norc", "--noprofile", "-c", `
		[[ -t 0 && -t 1 && ${BASH_VERSINFO[0]} -ge 4 && "$2" != *$'\n'* ]] || exit 3
		IFS= read -r -e -i "$2" -p "$1 " text && printf %s "$text" >&3`}},
}

// editLine shows text on a line that the user can change. It returns
// errNoLineEditor if there is no terminal or no shell that can do it.
func editLine(label, text string) (string, error) {
	// Ctrl+C is for the line editor, which puts the terminal back in order.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)

	for _, editor := range lineEditors {
		path, err := exec.LookPath(editor.shell)
		if err != nil {
			continue
		}
		result, err := runLineEditor(exec.Command(path, append(editor.args, "alias_manager", label, text)...))
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == noLineEditor {
			continue
		}
		if err != nil {
			fmt.Println() // the cursor is still on the line that was being edited
			return "", errNotAnswered
		}
		return result, nil
	}
	return "", errNoLineEditor
}

func runLineEditor(cmd *exec.Cmd) (string, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer r.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.ExtraFiles = []*os.File{w} // the first one is file 3
	err = cmd.Start()
	w.Close()
	if err != nil {
		return "", err
	}
	result, readErr := io.ReadAll(r)
	if err := cmd.Wait(); err != nil {
		return "", err
	}
	return string(result), readErr
}
