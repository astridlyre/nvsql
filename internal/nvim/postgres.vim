" Colours for PostgreSQL. Vim has none: its other SQL files take #>> for a comment, or a
" line that starts with "rem", and know nothing of $$.
syntax clear
syntax case ignore

syntax keyword sqlStatement all alter analyse analyze and any array as asc asymmetric atomic authorization begin between both by call cascade case cast check collate column commit concurrently conflict constraint copy create cross current_catalog current_date current_role current_schema current_time current_timestamp current_user deallocate default deferrable deferred delete desc discard distinct do drop
syntax keyword sqlStatement each else end enum except excluding execute exists explain extension extract fetch filter for foreign from full function generated grant group grouping having ilike immutable in index inherits initially inner inout insert instead intersect into is isnull join
syntax keyword sqlStatement language lateral leading left like limit listen localtime localtimestamp lock matched materialized merge natural not nothing notify notnull nowait nulls offset on only or order outer over overlaps partition placing policy primary procedure recursive references refresh reindex release replace reset restrict return returning returns revoke right rollback row rows
syntax keyword sqlStatement savepoint schema security select sequence session_user set setof show similar some stable start stored symmetric system_user table tablesample temp temporary then to trailing transaction trigger truncate union unique unlogged update user using vacuum values variadic verbose view volatile when where window with within
syntax keyword sqlStatement raise exception notice perform elsif loop while exit continue foreach declare

syntax keyword sqlType bigint bigserial bit bool boolean box bytea char character cidr circle date daterange dec decimal double float inet int int2 int4 int4range int8 int8range integer interval json jsonb jsonpath macaddr money numeric numrange oid precision real record refcursor regclass regnamespace regproc regrole regtype serial smallint smallserial text time timestamp timestamptz timetz trigger tsquery tsrange tstzrange tsvector uuid varbit varchar varying void xml

syntax keyword sqlSpecial true false null found

" Any name with a bracket behind it, so the user's own functions too.
syntax match sqlFunction "\<\h[[:alnum:]_$]*\ze("
syntax match sqlNumber "\<\d[0-9_]*\%(\.\d*\)\=\%(e[+-]\=\d\+\)\=\>"
" The type after ::, which may be one of the user's.
syntax match sqlType "\%(::\)\@2<=\h\w*"

syntax region sqlName start=+"+ end=+"+
syntax region sqlString start=+'+ end=+'+
syntax region sqlString start=+\<e'+ skip=+\\.+ end=+'+
" Between dollars there may be a function, so this gets colours as well. It ends where it
" ends, even in the middle of a text such as it's.
syntax region sqlBody matchgroup=sqlSpecial start=+\%(\w\|\$\)\@1<!\$\z(\%(\h\w*\)\=\)\$+ end=+\$\z1\$+ contains=TOP keepend

syntax match sqlComment "--.*$" contains=@Spell
syntax region sqlComment start="/\*" end="\*/" contains=sqlComment,@Spell
syntax sync minlines=300

highlight default link sqlStatement Statement
highlight default link sqlType Type
highlight default link sqlSpecial Special
highlight default link sqlFunction Function
highlight default link sqlNumber Number
highlight default link sqlName Identifier
highlight default link sqlString String
highlight default link sqlComment Comment
let b:current_syntax = 'sql'
