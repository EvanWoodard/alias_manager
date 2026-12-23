package server

const (
	ImportAlias    = "\n# This imports the aliases from alias manager\nif [ -f ~/.zsh/am/zsh_alias ]; then\n\tsource ~/.zsh/am/zsh_alias\nelse\n\tprint \"404: ~/.zsh/am/zsh_alias not found.\"\nfi\ntrap 'source ~/.zsh/am/zsh_alias' USR1\n"
	DefaultAliases = "# These are some default aliases, feel free to remove them\nalias ga='git add --all'\nalias gc='git commit -m'\nalias gp='git push'\n\n# Here begins your custom aliases\n"
)

const (
	reloadFile     = "reload.zsh"
	bashReloadFile = "reload.bash"
)

// ImportReload is added to .zshrc after ImportAlias, which stays as it is so
// that existing .zshrc files still match it.
const ImportReload = `
# This lets open shells pick up changes from alias manager
if [ -f ~/.zsh/am/reload.zsh ]; then
	source ~/.zsh/am/reload.zsh
fi
`

// ImportBash is added to the startup files of bash. Those can include .profile,
// which other shells read too.
const ImportBash = `
# This loads the aliases from alias manager
if [ -n "$BASH_VERSION" ] && [ -f ~/.zsh/am/reload.bash ]; then
	. ~/.zsh/am/reload.bash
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

// BashReloadScript does for bash what the .zshrc lines and ReloadScript do for
// zsh. It has to work in bash 3.2, which is the version that macOS has.
const BashReloadScript = `# Written by alias manager on every start, changes made here are lost.
[[ $- == *i* ]] || return 0

# Stands in for alias while the alias file is read, because zsh uses that file
# too. It skips global (-g) and suffix (-s) aliases, which bash does not have, and
# notes the others so that the ones removed later can be dropped.
_am_alias() {
	case "${1-}" in -g|-s) return 0 ;; esac
	local word
	for word in "$@"; do
		[[ "$word" == *=* ]] || continue
		_am_names[${#_am_names[@]}]="${word%%=*}"
		_am_values[${#_am_values[@]}]="${word#*=}"
	done
	builtin alias "$@"
}

# Sources the alias file if its contents changed since this shell last read it.
# It runs before each prompt, and passes on the status of the last command.
_am_reload() {
	local _am_status=$? _am_contents=
	if [[ -f ~/.zsh/am/zsh_alias ]]; then
		IFS= read -r -d '' _am_contents < ~/.zsh/am/zsh_alias || :
	fi
	[[ "$_am_contents" == "$_am_loaded" ]] && return $_am_status
	_am_loaded="$_am_contents"

	local -a _am_old_names _am_old_values
	_am_old_names=(${_am_names[@]+"${_am_names[@]}"})
	_am_old_values=(${_am_values[@]+"${_am_values[@]}"})
	_am_names=()
	_am_values=()
	if [[ -f ~/.zsh/am/zsh_alias ]]; then
		alias() { _am_alias "$@"; }
		source ~/.zsh/am/zsh_alias
		unset -f alias
	fi

	# Sourcing the file never takes an alias away, so drop the ones that it no
	# longer has. An alias whose value has changed since it was loaded is the
	# user's own, and is kept.
	local i kept=$'\n' now old
	for ((i = 0; i < ${#_am_names[@]}; i++)); do
		kept="$kept${_am_names[i]}"$'\n'
	done
	for ((i = 0; i < ${#_am_old_names[@]}; i++)); do
		[[ "$kept" == *$'\n'"${_am_old_names[i]}"$'\n'* ]] && continue
		now="$(builtin alias -- "${_am_old_names[i]}" 2>/dev/null)" || continue
		old="$(builtin alias -- "${_am_old_names[i]}=${_am_old_values[i]}"; builtin alias -- "${_am_old_names[i]}")"
		[[ "$now" == "$old" ]] && builtin unalias -- "${_am_old_names[i]}"
	done
	return $_am_status
}

# The first time, the file is read here and not in a function, so that variables
# declared in it are not local to the function.
_am_names=()
_am_values=()
_am_loaded=
if [[ -f ~/.zsh/am/zsh_alias ]]; then
	IFS= read -r -d '' _am_loaded < ~/.zsh/am/zsh_alias || :
	alias() { _am_alias "$@"; }
	source ~/.zsh/am/zsh_alias
	unset -f alias
fi

case "${PROMPT_COMMAND-}" in
	*_am_reload*) ;;
	*) PROMPT_COMMAND="_am_reload${PROMPT_COMMAND:+; $PROMPT_COMMAND}" ;;
esac
`
