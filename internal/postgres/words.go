package postgres

import (
	"slices"
	"strings"
)

// These are the ones people type often, not all there are.
var (
	keywords = slices.Concat(strings.Fields(`
		select from where and or not in is null like ilike similar between exists any some as distinct
		join left right inner full outer cross natural lateral on using group by having order asc desc nulls limit offset fetch first last
		union intersect except all with recursive ordinality materialized case when then else end over partition window filter within
		insert into values update set delete merge matched returning conflict do nothing default truncate
		create alter drop rename table view index sequence schema type extension database role policy function procedure trigger
		add column primary foreign key references unique constraint check generated always identity cascade restrict
		array row begin commit rollback start transaction savepoint release show reset explain analyze call execute prepare
		grant revoke vacuum refresh reindex copy lock comment temporary unlogged concurrently
		true false for of only if extract overlaps collate`), dataTypes)

	// dataTypes can follow ::.
	dataTypes = strings.Fields(`
		int integer bigint smallint numeric decimal real double char varchar character text bytea date time timestamp
		timestamptz timetz interval boolean bool uuid json jsonb jsonpath xml inet cidr macaddr bit varbit money name oid
		point box circle polygon tsvector tsquery int4range int8range numrange daterange tsrange tstzrange
		regclass regtype regproc regrole regnamespace
		serial bigserial`)

	// pseudoTypes stand for a type and a sequence, and only in a table.
	pseudoTypes = []string{"serial", "bigserial"}

	// reserved are the words that can't be a name without quotes, in any version from 15.
	reserved = strings.Fields(`
		all analyse analyze and any array as asc asymmetric both case cast check collate column constraint create current_catalog
		current_date current_role current_time current_timestamp current_user default deferrable desc distinct do else end except
		false fetch for foreign from grant group having in initially intersect into lateral leading limit localtime localtimestamp
		not null offset on only or order placing primary references returning select session_user some symmetric system_user table
		then to trailing true union unique user using variadic when where window with
		authorization binary collation concurrently cross current_schema freeze full ilike inner is isnull join left like natural
		notnull outer overlaps right similar tablesample verbose`)

	// functions leaves out those that are written like one, such as COALESCE, only in
	// grammatical.
	functions = strings.Fields(`
		count sum avg min max string_agg array_agg json_agg jsonb_agg json_object_agg jsonb_object_agg bool_and bool_or
		coalesce nullif greatest least cast
		concat concat_ws substring lower upper initcap trim ltrim rtrim length char_length replace translate
		left right lpad rpad position strpos split_part reverse repeat format quote_ident quote_literal
		regexp_replace regexp_match regexp_matches regexp_split_to_table starts_with
		round floor ceil abs power sqrt random sign trunc mod
		now date_trunc date_part extract age to_char to_date to_timestamp to_number make_date make_interval
		array_length array_position array_remove array_append unnest cardinality generate_series string_to_array array_to_string
		to_json to_jsonb json_build_object jsonb_build_object jsonb_build_array jsonb_set jsonb_array_elements
		jsonb_array_elements_text jsonb_each jsonb_each_text jsonb_object_keys jsonb_pretty jsonb_typeof
		row_number rank dense_rank lag lead first_value last_value ntile
		gen_random_uuid md5 version pg_size_pretty pg_total_relation_size pg_relation_size`)

	// grammatical are functions that only the parser knows.
	grammatical = []string{"coalesce", "nullif", "greatest", "least", "cast", "trim", "extract", "grouping"}

	// familiar leaves out what waits for something, takes a lock, reads files or runs SQL.
	familiar = strings.Fields(`
		acos asin atan atan2 cos cot degrees exp ln log log10 pi radians sin tan cbrt ceiling div factorial gcd lcm scale width_bucket
		ascii bit_length btrim chr decode encode left octet_length overlay quote_nullable regexp_count regexp_instr regexp_like
		regexp_split_to_array regexp_substr sha224 sha256 sha384 sha512 string_to_table substr to_hex normalize unistr
		clock_timestamp statement_timestamp transaction_timestamp timeofday date_bin isfinite justify_days justify_hours
		justify_interval make_time make_timestamp make_timestamptz timezone
		array_cat array_dims array_fill array_lower array_ndims array_positions array_prepend array_replace array_upper trim_array
		bit_and bit_or bit_xor every corr covar_pop covar_samp regr_slope regr_intercept regr_r2 regr_count stddev stddev_pop
		stddev_samp variance var_pop var_samp mode percentile_cont percentile_disc cume_dist percent_rank nth_value grouping
		array_to_json row_to_json json_build_array json_array_elements json_array_elements_text json_array_length json_each
		json_each_text json_extract_path json_extract_path_text json_object json_object_keys json_populate_record
		json_populate_recordset json_strip_nulls json_to_record json_to_recordset json_typeof jsonb_array_length
		jsonb_extract_path jsonb_extract_path_text jsonb_insert jsonb_object jsonb_path_exists jsonb_path_match jsonb_path_query
		jsonb_path_query_array jsonb_path_query_first jsonb_populate_record jsonb_populate_recordset jsonb_strip_nulls
		jsonb_to_record jsonb_to_recordset
		lower_inc upper_inc lower_inf upper_inf isempty range_merge int4range int8range numrange tsrange tstzrange daterange
		to_tsvector to_tsquery plainto_tsquery phraseto_tsquery websearch_to_tsquery ts_headline ts_rank ts_rank_cd setweight
		tsvector_to_array numnode
		host hostmask netmask network masklen broadcast family abbrev
		area center diameter height width radius npoints point box circle polygon path
		current_database current_schema current_schemas current_setting current_user session_user inet_client_addr inet_server_addr
		inet_server_port pg_backend_pid pg_postmaster_start_time pg_typeof has_table_privilege has_schema_privilege
		has_database_privilege pg_table_size pg_indexes_size pg_database_size pg_get_viewdef pg_get_indexdef pg_get_functiondef
		pg_get_constraintdef pg_get_expr pg_get_triggerdef pg_get_userbyid pg_get_serial_sequence pg_table_is_visible
		obj_description col_description shobj_description format_type to_regclass to_regtype to_regproc
		generate_subscripts currval lastval`)

	reshaping = strings.Fields(`
		create alter drop import
		commit end rollback abort
		set reset discard`)
	writing   = []string{"insert", "update", "delete", "merge", "into"}
	measuring = append([]string{"create", "execute", "declare", "refresh"}, writing...)
	reading   = map[string][]string{
		"select": {"into"}, "with": writing, "table": nil, "values": nil, "show": nil,
		"explain": {"analyze", "analyse"}, "explain analyze": measuring, "explain analyse": measuring,
		"set": nil, "reset": nil, // these end with the session
		"begin": nil, "start transaction": nil, "commit": {"prepared"}, "end": nil, "rollback": {"prepared"}, "abort": nil,
		"savepoint": nil, "release": nil, "declare": nil, "fetch": nil, "move": nil, "close": nil, "deallocate": nil,
	}
)
