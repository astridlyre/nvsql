# Completes nvsql in fish. nvsql itself says what fits; this only passes it on.
function __nvsql_complete
    set -l words (commandline -opc)
    set -l program $words[1]
    set -e words[1]
    $program __complete $words (commandline -ct) 2>/dev/null
end
complete -c nvsql -f -a '(__nvsql_complete)'
