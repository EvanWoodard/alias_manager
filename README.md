# Alias Manager

A CLI tool that manages your aliases for zsh and bash. Aliases you create, change or remove take effect in the terminals you already have open.

```
$ alias_manager new gs "git status"
AL: Created gs: git status

$ alias_manager list
ga  git add --all
gc  git commit -m
gp  git push
gs  git status
```

## Install

On a Mac, download the latest version:

```sh
sudo mkdir -p /usr/local/bin
curl -fsSL "https://github.com/EvanWoodard/alias_manager/releases/latest/download/alias_manager_Darwin_$(uname -m).tar.gz" |
  sudo tar -xzf - -C /usr/local/bin
```

On Linux, install it with [Go](https://go.dev/dl/), which also works on a Mac:

```sh
go install github.com/EvanWoodard/alias_manager@latest
```

The first time it runs, it adds a few lines to your `.zshrc`, or to your `.bashrc` if bash is your login shell. Open a new terminal after that, and your aliases are there.

## Commands

Without a command, `alias_manager` opens a prompt where you can type these one after another.

| Command | Short | What it does |
| --- | --- | --- |
| `new gs "git status"` | `n` | Creates an alias |
| `edit gs` | `e` | Lets you change the command in place, or give the new one: `edit gs "git status -sb"` |
| `rename gs gst` | `mv` | Gives an alias another name |
| `remove gs` | `r` | Removes one or more aliases |
| `list` | `l` | Shows all aliases |
| `search git` | `s` | Shows the aliases that contain some text |
| `undo` | `u` | Takes back the last change. A second `undo` brings it back. It asks first if you also edited the file by hand |
| `suggest` | | Finds long commands you type often, and offers short names for them |
| `setup bash` | | Loads your aliases in another shell too (`zsh` or `bash`) |
| `version` | | Shows which version this is |
| `help` | `h` | Lists the commands |

It asks for a name or command that you leave out.

**Replacing and hiding.** It asks before it replaces an alias, or creates one that hides a command, such as `ls`. To skip the question, put `--force` in front of the name: `new --force ls "eza -l"`.

**Suggestions.** `suggest` reads your shell history on your computer, only when you run it, and sends nothing anywhere. It tries to leave out commands with a password or key in them, but it cannot recognise them all, so look before you accept.

**zsh extras.** Put `-g` in front of the name for a global alias, or `-s` for a suffix alias: `new -g G "| grep"`. Bash does not have these, so it skips them.

## Your alias file

Aliases are kept in `~/.zsh/am/zsh_alias`, which both shells read. You can edit it by hand and add comments or functions, and they stay when the tool saves. If you use bash too, keep in mind that it has to understand what you add.

If an alias contains a variable that your shell fills in when it starts, such as `alias ll="ls $LS_OPTS"`, change it in the file rather than with `edit`.

In zsh, an open terminal picks up changes when you press Enter. In bash, it does so at the next prompt.

## Development

```sh
go build .
go test ./...
```

Some tests need zsh or bash, and are skipped without them.

To publish a new version, open the [Release workflow](https://github.com/EvanWoodard/alias_manager/actions/workflows/release.yml), choose **Run workflow**, and enter a version such as `v1.0.0`.
