package mysql

import "strings"

// These are the ones people type often, not all there are.
var (
	keywords = strings.Fields(`
		select from where and or not in is null like between exists as distinct
		join left right inner cross on using group by having order asc desc limit offset
		union all with recursive case when then else end over partition window
		insert into values update set delete replace ignore duplicate key
		create alter drop truncate rename table view index column database procedure function trigger
		add modify change primary foreign references unique constraint default auto_increment check
		int bigint smallint tinyint decimal float double char varchar text blob date datetime timestamp time year json enum unsigned
		begin commit rollback start transaction show describe explain analyze use call kill
		tables columns databases processlist status variables warnings grants
		if interval div mod regexp true false for lock unlock force`)

	functions = strings.Fields(`
		count sum avg min max group_concat json_arrayagg json_objectagg
		coalesce ifnull nullif greatest least cast convert
		concat concat_ws substring substring_index lower upper trim ltrim rtrim length char_length replace
		left right lpad rpad locate instr reverse repeat format hex unhex regexp_replace regexp_like
		round floor ceil abs power sqrt rand sign truncate
		now curdate curtime date time year month day hour minute second
		date_add date_sub datediff timediff timestampdiff date_format str_to_date unix_timestamp from_unixtime last_day dayofweek
		json_extract json_unquote json_object json_array json_contains json_length json_set json_table
		row_number rank dense_rank lag lead first_value last_value ntile
		uuid uuid_to_bin bin_to_uuid md5 sha2 last_insert_id row_count database user version connection_id sleep`)

	reshaping = []string{"create", "alter", "drop", "rename", "use"}
	writing   = []string{"insert", "update", "delete", "replace", "outfile", "dumpfile"}
	reading   = map[string][]string{
		"select": {"outfile", "dumpfile"}, "with": writing, "table": {"outfile", "dumpfile"}, "values": {"outfile", "dumpfile"},
		"explain": nil, "describe": nil, "desc": nil, "explain analyze": writing, "describe analyze": writing, "desc analyze": writing,
		"show": nil, "help": nil, "checksum": nil, "use": nil, "do": nil,
		"set":   {"global", "persist", "persist_only", "password", "default"}, // the others end with the session
		"begin": nil, "start transaction": nil, "commit": nil, "rollback": nil, "savepoint": nil, "release": nil,
	}
)
