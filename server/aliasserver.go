package server

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type CliServer interface {
	Shutdown(context.Context)
	Run(context.Context)
	RunCmd(context.Context, string)
}

type aliasServer struct {
	inputSrc io.Reader
	aliases map[string]string
	path string
	file string
	reloadShells func()
}

func New(path, aliasFile string) CliServer {
	as := aliasServer{
		path: path,
		file: aliasFile,
	}
	as.reloadShells = as.updateAllRunningShells
	as.Setup()
	return &as
}

func (a *aliasServer) Setup() {
	a.aliases = make(map[string]string)
	a.setupAliasFile()
	a.checkAliases()
	a.inputSrc = os.Stdin
}

func (a *aliasServer) Shutdown(ctx context.Context) {
	a.log("Shutting down...")
	os.Exit(0)
}

func (a *aliasServer) Run(ctx context.Context) {
	a.writeToUser("")
	a.writeToUser("Alias Shell")
	a.writeToUser("---------------------")

	for {
		select {
		case <-ctx.Done():
			return
		default:
			a.promptUser("->")
			cmd := a.readLine()

			a.RunCmd(ctx, cmd)
		}
	}
}

func (a *aliasServer) RunCmd(ctx context.Context, cmd string) {
	switch cmd {
		case "new", "create", "n":
			a.promptUser("New alias name:")
			name := a.readLine()
			a.promptUser("Alias function:")
			fn := a.readLine()

			a.createAlias(name, fn)
		case "list", "l":
			a.listAliases()
		case "remove", "r":
			a.promptUser("Alias to remove:")
			alias := a.readLine()
			a.removeAlias(alias)
		case "exit", "close", "q":
			a.log("Bye")
			a.Shutdown(nil)
		case "hi", "hello":
			a.log("hello, Yourself")
		case "help", "h":
			a.writeToUser("Commands:")
			a.writeToUser("new (create, n): Creates new alias")
			a.writeToUser("list (l): Lists created aliases")
			a.writeToUser("remove (r): Removes alias")
			a.writeToUser("exit (close, q): exit Al")
		default:
			a.writeToUser(fmt.Sprintf("Unknown command: %s", cmd))
			a.RunCmd(ctx, "help")
	}
}

func (a *aliasServer) readLine() string {
	r := bufio.NewReader(a.inputSrc)
	text, _ := r.ReadString('\n')

	text = strings.Replace(text, "\n", "", -1)
	return text
}

func (a *aliasServer) createAlias(name, fn string) {
	name, err := normalizeName(name)
	if err != nil {
		a.log(fmt.Sprintf("Could not create the alias: %v", err))
		return
	}
	a.log(fmt.Sprintf("Creating your alias, sit tight! Alias: %s:%s", name, fn))

	entries, err := a.readEntries()
	if err != nil {
		return
	}
	a.writeEntries(setAlias(entries, name, fn))
}

func (a *aliasServer) listAliases() {
	a.log("Listing Aliases")
	a.checkAliases()
	for cmd, fn := range a.aliases {
		a.writeToUser(fmt.Sprintf("%s : %s", cmd, fn))
	}
}

func (a *aliasServer) removeAlias(alias string) {
	name, err := normalizeName(alias)
	if err != nil {
		a.log(fmt.Sprintf("Could not remove the alias: %v", err))
		return
	}

	entries, err := a.readEntries()
	if err != nil {
		return
	}
	entries, found := deleteAlias(entries, name)
	if !found {
		a.log(fmt.Sprintf("Could not find an alias named %s", name))
		return
	}
	a.writeEntries(entries)
}

func (a *aliasServer) checkAliases() {
	entries, err := a.readEntries()
	if err != nil {
		return
	}
	a.setAliases(entries)
}

func (a *aliasServer) setAliases(entries []entry) {
	a.aliases = make(map[string]string)
	for _, e := range entries {
		if e.name != "" {
			a.aliases[e.name] = e.value
		}
	}
}

// readEntries reads the alias file fresh each time, so that edits made by hand
// since the last read are kept.
func (a *aliasServer) readEntries() ([]entry, error) {
	content, err := os.ReadFile(filepath.Join(a.path, a.file))
	if err != nil {
		if os.IsNotExist(err) {
			a.log("Could not find the alias list file. Restart the alias server to re-initialize it")
		} else {
			a.log(fmt.Sprintf("Could not read the alias list file: %v", err))
		}
		return nil, err
	}
	return parseAliasFile(string(content)), nil
}

func (a *aliasServer) writeEntries(entries []entry) {
	a.log("Writing aliases to file")
	err := os.WriteFile(filepath.Join(a.path, a.file), []byte(formatAliasFile(entries)), 0644)
	if err != nil {
		a.log(err.Error())
		return
	}
	a.setAliases(entries)

	a.reloadShells()
}

func (a *aliasServer) updateAllRunningShells() {
	a.log("Getting terminal instances")
	grep := exec.Command("grep", "/bin/zsh \\| -zsh")
	ps := exec.Command("ps", "ax")

	psPipe, _ := ps.StdoutPipe()

	defer psPipe.Close()
	grep.Stdin = psPipe
	ps.Start()

	res, _ := grep.Output()

	lines := strings.Split(strings.TrimSpace(string(res)), "\n")
	var pids []string
	for _, line := range lines {
		if strings.Contains(line, "grep") {
			continue
		}
		line = strings.TrimSpace(line)
		lineArr := strings.Split(line, " ")
		pids = append(pids, lineArr[0])
	}

	for _, pid := range pids {
		usrCmd := exec.Command("kill", "-USR1", pid)
		usrCmd.Start()
	}
}

func (a *aliasServer) setupAliasFile() {
	err := os.MkdirAll(a.path, os.ModePerm)
	if err != nil {
		fmt.Println(err)
		return
	}

	_, err = os.OpenFile(filepath.Join(a.path, a.file), os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		if os.IsNotExist(err) {
			file, err := os.Create(filepath.Join(a.path, a.file))
			if err != nil {
				fmt.Println("Uh-Oh, could not create a zsh_alias file...")
				os.Exit(1)
			}

			a.writeDefaultAliases(file)
		}
	}
}

func (a *aliasServer) writeDefaultAliases(file *os.File) {
	contents, err := os.ReadFile(filepath.Join(a.path, a.file))
	if err != nil {
		fmt.Println(err)
	}
	if !strings.Contains(string(contents), DefaultAliases) {
		fmt.Println("Alias file does not contain default aliases, adding now...")
		_, err = file.WriteString(DefaultAliases)
		if err != nil {
			fmt.Println(err)
		}
	} else {
		fmt.Println("Alias file already contains default aliases, skipping...")
	}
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
