# Completes nvsql in bash. nvsql itself says what fits; this only passes it on.
_nvsql() {
    local line=${COMP_LINE:0:COMP_POINT} words=() count=0 i rest piece
    # Bash also splits at signs such as ":". Put back together what no space
    # separates, and stop at the cursor.
    for ((i = 0; i <= COMP_CWORD; i++)); do
        rest=${line#"${line%%[![:space:]]*}"}
        piece=${COMP_WORDS[i]}
        ((i == COMP_CWORD)) && piece=$rest
        if ((count == 0)) || [[ $rest != "$line" ]]; then
            words[count++]=$piece
        else
            words[count - 1]+=$piece
        fi
        line=${rest#"$piece"}
    done

    local typed=${words[count - 1]} quote= skipped= sign word text
    case $typed in [\"\']*) quote=${typed:0:1} ;; esac
    if [[ -z $quote ]]; then
        # Bash replaces only what follows the last of these signs, but an "@" is
        # replaced too.
        for sign in : = @; do
            if [[ $COMP_WORDBREAKS == *"$sign"* && $typed == *"$sign"* ]]; then
                rest=${typed%"$sign"*}${sign#@}
                ((${#rest} > ${#skipped})) && skipped=$rest
            fi
        done
    fi

    COMPREPLY=()
    while IFS=$'\t' read -r word _; do
        case $quote in
            \') [[ $word == *\'* ]] && continue; text=$word ;;
            \") text=${word//\\/\\\\} text=${text//\"/\\\"} text=${text//\$/\\\$} text=${text//\`/\\\`} ;;
            *) printf -v text %q "$word" ;;
        esac
        if [[ $quote$text == "$typed"* || $quote$word == "$typed"* ]]; then
            COMPREPLY+=("${text#"$skipped"}")
        fi
    done < <("$1" __complete "${words[@]:1:count-2}" "$typed" 2>/dev/null)
}
complete -F _nvsql nvsql
