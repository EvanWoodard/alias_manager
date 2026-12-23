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
zmodload zsh/mapfile zsh/parameter

# Sources the alias file if its contents changed since this shell last read it.
_am_reload() {
	local contents="${mapfile[$HOME/.zsh/am/zsh_alias]-}"
	[[ "$contents" == "$_am_loaded" ]] && return 0
	typeset -g _am_loaded="$contents"
	[[ -f ~/.zsh/am/zsh_alias ]] && source ~/.zsh/am/zsh_alias
	_am_forget_removed "$contents"
	return 0
}

# Sourcing the file never takes an alias away, so this drops the ones that an
# earlier version of the file defined and the version in $1 does not. An alias
# whose value has changed since it was loaded is the user's own, and is kept.
_am_forget_removed() {
	emulate -L zsh
	setopt extended_glob
	local line key flag name value
	local -a match mbegin mend
	local -A current
	for line in "${(@f)1}"; do
		[[ "$line" == (#b)alias[[:space:]]##((-[gs])[[:space:]]##|)(--[[:space:]]##|)([^[:space:]=]##)=* ]] || continue
		flag="$match[2]" name="${(Q)match[4]}"
		_am_alias_value "$flag" "$name"
		current[$flag:$name]="$value"
	done
	for key in "${(@k)_am_aliases}"; do
		(( ${+current[$key]} )) && continue
		flag="${key%%:*}" name="${key#*:}"
		_am_alias_value "$flag" "$name" || continue
		[[ "$value" == "${_am_aliases[$key]}" ]] && unalias ${flag:#-g} -- "$name"
	done
	_am_aliases=("${(@kv)current}")
}

# Sets value, which the caller declares, and fails if there is no such alias.
_am_alias_value() {
	case "$1" in
		-g) value="${galiases[$2]-}"; (( ${+galiases[$2]} )) ;;
		-s) value="${saliases[$2]-}"; (( ${+saliases[$2]} )) ;;
		*) value="${aliases[$2]-}"; (( ${+aliases[$2]} )) ;;
	esac
}

# .zshrc has just sourced the alias file, so what it holds now is loaded.
typeset -g _am_loaded="${mapfile[$HOME/.zsh/am/zsh_alias]-}"
typeset -gA _am_aliases
_am_forget_removed "$_am_loaded"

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
