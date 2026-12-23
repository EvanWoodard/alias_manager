package server

const (
	ImportAlias    = "\n# This imports the aliases from alias manager\nif [ -f ~/.zsh/am/zsh_alias ]; then\n\tsource ~/.zsh/am/zsh_alias\nelse\n\tprint \"404: ~/.zsh/am/zsh_alias not found.\"\nfi\ntrap 'source ~/.zsh/am/zsh_alias' USR1\n"
	DefaultAliases = "# These are some default aliases, feel free to remove them\nalias ga='git add --all'\nalias gc='git commit -m'\nalias gp='git push'\n\n# Here begins your custom aliases\n"
)

const reloadFile = "reload.zsh"

// ImportReload is added to .zshrc after ImportAlias, which stays as it is so
// that existing .zshrc files still match it.
const ImportReload = `
# This lets open shells pick up changes from alias manager
if [ -f ~/.zsh/am/reload.zsh ]; then
	source ~/.zsh/am/reload.zsh
fi
`

// ReloadScript makes each shell look for changes itself. Saving must not signal
// other processes: USR1 terminates any zsh that has not trapped it, and scripts
// and subshells never have.
const ReloadScript = `# Written by alias manager on every start, changes made here are lost.
zmodload zsh/mapfile

# Sources the alias file if its contents changed since this shell last read it.
_am_reload() {
	local contents="${mapfile[$HOME/.zsh/am/zsh_alias]-}"
	[[ "$contents" == "$_am_loaded" ]] && return 0
	typeset -g _am_loaded="$contents"
	[[ -f ~/.zsh/am/zsh_alias ]] && source ~/.zsh/am/zsh_alias
	return 0
}

# .zshrc has just sourced the alias file, so what it holds now is loaded.
typeset -g _am_loaded="${mapfile[$HOME/.zsh/am/zsh_alias]-}"

autoload -Uz add-zsh-hook
add-zsh-hook precmd _am_reload

# precmd does not run again for a prompt that is already waiting. This runs when
# Enter is pressed, before the line is parsed, so its aliases are up to date.
# zsh before 5.3 lacks this helper and catches up at the next prompt instead.
# The helper does nothing unless zsh/zle, normally loaded later, is there.
zmodload zsh/zle
autoload -Uz add-zle-hook-widget
add-zle-hook-widget line-finish _am_reload 2>/dev/null
`
