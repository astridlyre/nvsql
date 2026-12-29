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

	// familiar leaves out what waits for something, takes a lock or reads files.
	familiar = strings.Fields(`
		row recursive against member of any some or xor signed binary nchar rollup lateral
		bit_and bit_or bit_xor std stddev stddev_pop stddev_samp variance var_pop var_samp bit_count
		isnull adddate addtime convert_tz current_date current_time current_timestamp dayname dayofmonth dayofyear extract
		from_days get_format localtime localtimestamp makedate maketime microsecond monthname period_add period_diff quarter
		sec_to_time subdate subtime sysdate timestampadd time_format time_to_sec to_days to_seconds
		utc_date utc_time utc_timestamp week weekday weekofyear yearweek
		aes_decrypt aes_encrypt compress random_bytes sha sha1 statement_digest statement_digest_text uncompress uncompressed_length
		charset coercibility collation current_role current_user found_rows icu_version schema session_user system_user
		json_array_append json_array_insert json_contains_path json_depth json_insert json_keys json_merge json_merge_patch
		json_merge_preserve json_overlaps json_pretty json_quote json_remove json_replace json_schema_valid
		json_schema_validation_report json_search json_storage_free json_storage_size json_type json_valid json_value
		any_value grouping inet6_aton inet6_ntoa inet_aton inet_ntoa is_ipv4 is_ipv4_compat is_ipv4_mapped is_ipv6 is_uuid
		name_const uuid_short acos asin atan atan2 ceiling conv cos cot crc32 degrees exp ln log log10 log2 pi pow radians sin tan
		ascii bin bit_length character_length elt export_set field find_in_set from_base64 lcase make_set match mid
		oct octet_length ord position quote regexp_instr regexp_substr soundex space strcmp substr to_base64 ucase weight_string
		cume_dist nth_value percent_rank extractvalue updatexml format_bytes format_pico_time
		geomcollection geometrycollection linestring multilinestring multipoint multipolygon point polygon
		mbrcontains mbrcoveredby mbrcovers mbrdisjoint mbrequals mbrintersects mbroverlaps mbrtouches mbrwithin
		st_area st_asbinary st_asgeojson st_astext st_buffer st_buffer_strategy st_centroid st_collect st_contains st_convexhull
		st_crosses st_difference st_dimension st_disjoint st_distance st_distance_sphere st_endpoint st_envelope st_equals
		st_exteriorring st_frechetdistance st_geohash st_geomcollfromtext st_geomcollfromwkb st_geometryn st_geometrytype
		st_geomfromgeojson st_geomfromtext st_geomfromwkb st_hausdorffdistance st_interiorringn st_intersection st_intersects
		st_isclosed st_isempty st_issimple st_isvalid st_latfromgeohash st_latitude st_length st_linefromtext st_linefromwkb
		st_lineinterpolatepoint st_lineinterpolatepoints st_longfromgeohash st_longitude st_makeenvelope st_mlinefromtext
		st_mlinefromwkb st_mpointfromtext st_mpointfromwkb st_mpolyfromtext st_mpolyfromwkb st_numgeometries
		st_numinteriorrings st_numpoints st_overlaps st_pointatdistance st_pointfromgeohash st_pointfromtext st_pointfromwkb
		st_pointn st_polyfromtext st_polyfromwkb st_simplify st_srid st_startpoint st_swapxy st_symdifference st_touches
		st_transform st_union st_validate st_within st_x st_y`)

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
