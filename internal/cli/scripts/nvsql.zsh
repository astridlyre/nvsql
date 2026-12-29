#compdef nvsql
# Completes nvsql in zsh. nvsql itself says what fits; this only passes it on.
_nvsql() {
    local line
    local -a found shown
    for line in "${(@f)$("${(Q)words[1]}" __complete "${(@Q)words[2,CURRENT-1]}" "$PREFIX" 2>/dev/null)}"; do
        [[ -n $line ]] || continue
        found+=("${line%%$'\t'*}")
        shown+=("${line/$'\t'/  }")
    done
    compadd -l -d shown -a found
}
if [[ $funcstack[1] == _nvsql ]]; then
    _nvsql "$@" # it was loaded from a folder in fpath, to complete right now
else
    compdef _nvsql nvsql
fi
