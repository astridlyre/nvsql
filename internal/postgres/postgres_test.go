package postgres

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/db/dbtest"
	"flat9.dev/nvsql/internal/sqltext"
)

func good(t testing.TB) db.Target {
	t.Helper()
	server(t) // or the test is skipped
	return db.Target{Password: db.NewSecret("nvsql-test"), Fields: map[string]string{
		"host": "127.0.0.1", "port": "3398", "user": "postgres", "database": "nvsql_test", "tls": "preferred",
	}}
}

func with(target db.Target, pairs ...string) db.Target {
	fields := maps.Clone(target.Fields)
	if fields == nil {
		fields = map[string]string{}
	}
	for i := 0; i < len(pairs); i += 2 {
		fields[pairs[i]] = pairs[i+1]
	}
	return db.Target{Fields: fields, Password: target.Password}
}

func open(t testing.TB, target db.Target) *session {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	opened, err := Adapter{}.Open(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = opened.Close() })
	return opened.(*session)
}

func (s *session) must(t testing.TB, statement string) db.Result {
	t.Helper()
	result, err := s.Run(t.Context(), statement, some)
	if err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
	return result
}

func TestDescription(t *testing.T) { dbtest.Describes(t, Adapter{}) }

func TestContract(t *testing.T) {
	good := good(t)
	dbtest.Run(t, dbtest.Subject{Adapter: Adapter{}, Good: good, Broken: map[string]db.Target{
		"nobody listens":   with(good, "port", closedPort(t)),
		"unknown host":     with(good, "host", "no-such-host.invalid"),
		"unknown database": with(good, "database", "no_such_database"),
		"no such socket":   with(good, "host", t.TempDir()),
		"not a port":       with(good, "port", "99999"),
	},
		Types: []string{"varbinary(300)", "bytea", "datetime", "timestamp"},
		Slow:  "select pg_sleep(20)", Endless: endless,
		Values: map[string]db.Value{
			"select null":                {},
			"select ''":                  {Kind: db.Text},
			"select 'é日👍'":               {Kind: db.Text, Text: "é日👍"},
			"select 9223372036854775807": {Kind: db.Number, Text: "9223372036854775807"},
			"select 123456789012345678901234567890.123450": {Kind: db.Number, Text: "123456789012345678901234567890.123450"},
			"select 1.10::numeric(5,2)":                    {Kind: db.Number, Text: "1.10"},
			"select 0.1::real":                             {Kind: db.Number, Text: "0.1"},
			"select 0.1::float8 + 0.2":                     {Kind: db.Number, Text: "0.30000000000000004"},
			"select true":                                  {Kind: db.Text, Text: "true"},
			"select false":                                 {Kind: db.Text, Text: "false"},
			"select '\\x00ff'::bytea":                      {Kind: db.Binary, Text: "\x00\xff"},
			"select ''::bytea":                             {Kind: db.Binary},
			"select '{\"a\": 1}'::jsonb":                   {Kind: db.Text, Text: `{"a": 1}`},
			"select array[true, null]":                     {Kind: db.Text, Text: "{t,NULL}"},
			"select timestamp '2024-01-02 03:04:05.6'":     {Kind: db.Text, Text: "2024-01-02 03:04:05.6"},
		}})
}

// Some servers still write bytes in the old way.
func TestEscapedBytes(t *testing.T) {
	s := open(t, good(t))
	s.must(t, "set bytea_output = 'escape'")
	var all strings.Builder
	for i := range 256 {
		fmt.Fprintf(&all, "%02x", i)
	}
	got := s.must(t, "select '\\x"+all.String()+"'::bytea").Rows[0][0]
	if got.Kind != db.Binary || len(got.Text) != 256 || got.Text[0] != 0 || got.Text['\\'] != '\\' || got.Text[255] != 255 {
		t.Errorf("got %+q", got)
	}
}

func TestAffectedRows(t *testing.T) {
	s := open(t, good(t))
	s.must(t, "create temporary table t (a int primary key, b int)")
	for _, tt := range []struct {
		statement      string
		affected, rows int
	}{
		{"insert into t select g, g from generate_series(1, 5) g", 5, 0},
		{"insert into t values (1, 1) on conflict do nothing", 0, 0},
		{"with x as (select 2 as n) update t set b = 0 where a in (select n from x)", 1, 0},
		{"update t set b = 1 where a < 3 returning a", db.Unknown, 2},
		{"merge into t using (values (5, 50), (6, 60)) v (a, b) on t.a = v.a when matched then update set b = v.b when not matched then insert values (v.a, v.b)", 2, 0},
		{"delete from t where a = 6", 1, 0},
		{"with gone as (delete from t where a = 5 returning a) select a from gone", db.Unknown, 1},
		{"truncate t", db.Unknown, 0},
		{"select * from t", db.Unknown, 0},
		{"begin", db.Unknown, 0},
	} {
		got := s.must(t, tt.statement)
		if got.Affected != int64(tt.affected) || len(got.Rows) != tt.rows {
			t.Errorf("%s: %d affected and %d rows", tt.statement, got.Affected, len(got.Rows))
		}
	}
}

// Whoever loses something by a cancel must not be cancelled.
func TestBatchFor(t *testing.T) {
	for _, tt := range []struct {
		statement string
		status    byte
		want      uint32
	}{
		{"select * from t", 'I', allRows},
		{"select count(*), max(a) from t where b in (1, 2)", 'I', allRows},
		{"select * from t", 'T', someRows},
		{"select * from t", 'E', someRows},
		{"insert into t values (1) returning a", 'I', someRows},
		{"with x as (delete from t returning a) select * from x", 'I', someRows},
		{"select next_invoice()", 'I', someRows}, // someone wrote it, to do anything
		{"select pg_advisory_lock(1)", 'I', someRows},
		{"select nextval('s')", 'I', someRows},
	} {
		if got := batchFor(tt.statement, tt.status); got != tt.want {
			t.Errorf("%s in %c: %d", tt.statement, tt.status, got)
		}
	}
}

func TestLostSession(t *testing.T) {
	victim, killer := open(t, good(t)), open(t, good(t))
	id := victim.must(t, "select pg_backend_pid()").Rows[0][0].Text
	var killing sync.WaitGroup
	defer killing.Wait()
	killing.Go(func() {
		time.Sleep(100 * time.Millisecond)
		_, _ = killer.Run(context.Background(), "select pg_terminate_backend("+id+")", some)
	})
	for _, statement := range []string{"select pg_sleep(5)", "select 1"} {
		_, err := victim.Run(t.Context(), statement, some)
		if !errors.Is(err, db.ErrSessionLost) {
			t.Errorf("%s: %v", statement, err)
		}
		if statement != "select 1" && !strings.Contains(fmt.Sprint(err), "terminating connection") {
			t.Errorf("doesn't say why: %v", err)
		}
	}
	if victim.Ping(t.Context()) == nil {
		t.Error("it still answers")
	}
}

// PostgreSQL can hang up on idle sessions, and we notice when we come back.
func TestIdleTooLong(t *testing.T) {
	s := open(t, good(t))
	s.must(t, "set idle_session_timeout = 200")
	time.Sleep(500 * time.Millisecond)
	if _, err := s.Run(t.Context(), "select 1", some); !errors.Is(err, db.ErrSessionLost) {
		t.Errorf("error = %v", err)
	}
}

// The heartbeat must not take a transaction that failed for a lost connection.
func TestPingInAnyTransaction(t *testing.T) {
	s := open(t, good(t))
	s.must(t, "begin")
	for _, statement := range []string{"select 1", "select no_such_column"} {
		_, _ = s.Run(t.Context(), statement, some)
		if err := s.Ping(t.Context()); err != nil {
			t.Errorf("after %s: %v", statement, err)
		}
	}
	if s.conn.TxStatus() != 'E' {
		t.Error("the transaction didn't fail, so this proves nothing")
	}
}

// A savepoint of the user is the way back from a mistake, and ours must not get in its way.
func TestSavepoints(t *testing.T) {
	s := open(t, good(t))
	s.must(t, "begin")
	s.must(t, "create temporary table kept as select 1 as n")
	s.must(t, "savepoint here")
	if n, err := s.Count(t.Context(), "select * from kept", 1); err != nil || n != 1 {
		t.Errorf("counted %d, %v", n, err)
	}
	if _, err := s.Run(t.Context(), "rollback to savepoint "+ours, some); err == nil {
		t.Error("ours is still there")
	}
	for _, tt := range []struct {
		statement string
		want      db.Transaction
	}{{"rollback to savepoint here", db.OpenTransaction}, {"insert into kept values (2)", db.OpenTransaction}, {"commit", db.NoTransaction}} {
		s.must(t, tt.statement)
		if got, _ := s.Transaction(t.Context()); got != tt.want {
			t.Errorf("after %s: %s", tt.statement, got)
		}
	}
	if got := s.must(t, "select count(*) from kept").Rows[0][0].Text; got != "2" {
		t.Errorf("%s rows are left", got)
	}
}

// PostgreSQL answers a commit with a rollback if the transaction had failed, and calls that
// a success.
func TestCommitThatRollsBack(t *testing.T) {
	s := open(t, good(t))
	for _, statement := range []string{"commit", "END", "commit and chain"} {
		s.must(t, "begin")
		_, _ = s.Run(t.Context(), "selec", some)
		if _, err := s.Run(t.Context(), statement, some); err == nil || !strings.Contains(err.Error(), "rolled back") {
			t.Errorf("%s: %v", statement, err)
		}
		_, _ = s.Run(t.Context(), "rollback", some)
	}
	s.must(t, "begin")
	_, _ = s.Run(t.Context(), "selec", some)
	s.must(t, "abort")
}

func TestCopyNeedsMore(t *testing.T) {
	s := open(t, good(t))
	s.must(t, "create temporary table t (a int)")
	s.must(t, "begin")
	for _, statement := range []string{"copy t from stdin", "COPY t (a) FROM STDIN with (format csv)", "-- x\ncopy (select * from pg_class) to stdout"} {
		if _, err := s.Run(t.Context(), statement, some); err == nil || !strings.Contains(err.Error(), "psql") {
			t.Errorf("%s: %v", statement, err)
		}
		s.must(t, "select 1") // the transaction is fine
	}
}

func TestMistakes(t *testing.T) {
	s := open(t, good(t))
	s.must(t, "create temporary table t (a int primary key, b text)")
	dbtest.Mistakes(t, s, syntax, map[string]string{
		"«selec» 1":            "syntax error at or near",
		"select 1 «+»":         "syntax error at end of input",
		"select «nope» from t": `column "nope" does not exist`,
		"select 'é日👍', a\nfrom t\nwhere «nope» = 1": `column "nope" does not exist`,
		"select * from «no_such»":                   `relation "no_such" does not exist`,
		"select * from «no.such»":                   `relation "no.such" does not exist`,
		"select x.a from t x where «t.a» = 1":       "invalid reference to FROM-clause entry",
		"select «no_function»(1)":                   "function no_function(",
		"select a «=» b from t":                     "operator does not exist: integer = text",
		"insert into t (a, «c») values (1, 2)":      `column "c" of relation "t" does not exist`,
		"select * from t where a = «'x'»":           "invalid input syntax for type integer",
		"«»select 1 / 0":                            "division by zero",
		"«»drop table no_such":                      `table "no_such" does not exist`,
	})
}

// What helps is in more than the message.
func TestErrorsAreComplete(t *testing.T) {
	s := open(t, good(t))
	s.must(t, "create temporary table orders (customer_id int primary key)")
	s.must(t, "insert into orders values (7)")
	for statement, want := range map[string][]string{
		"select customer_ids from orders":                                  {`column "customer_ids" does not exist`, "Hint: ", "customer_id"},
		"insert into orders values (7)":                                    {"duplicate key", "Detail: ", "(7)"},
		"do $$ begin raise exception 'enough' using hint = 'stop'; end $$": {"enough", "Hint: stop"},
	} {
		_, err := s.Run(t.Context(), statement, some)
		for _, part := range want {
			if !strings.Contains(fmt.Sprint(err), part) {
				t.Errorf("%s: %v lacks %q", statement, err, part)
			}
		}
	}
}

func closedPort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	return port
}

func TestDatabaseIsOptional(t *testing.T) {
	s := open(t, with(good(t), "database", ""))
	if got := s.must(t, "select current_database()").Rows[0][0].Text; got != "postgres" { // named like the user
		t.Errorf("connected to %s", got)
	}
}

// Only the config and the keyring say where to go and how to get in.
func TestEnvironmentIsIgnored(t *testing.T) {
	good := good(t)
	for name, value := range map[string]string{
		"PGHOST": "no-such-host.invalid", "PGPORT": "1", "PGDATABASE": "no_such_database", "PGPASSWORD": "nvsql-test",
		"PGOPTIONS": "-c statement_timeout=1", "PGSSLMODE": "verify-full", "PGTARGETSESSIONATTRS": "standby", "PGCONNECT_TIMEOUT": "nonsense",
	} {
		t.Setenv(name, value)
	}
	if got := open(t, with(good, "database", "")).must(t, "show statement_timeout").Rows[0][0].Text; got != "0" {
		t.Errorf("statement_timeout is %s", got)
	}
	_, err := Adapter{}.Open(t.Context(), db.Target{Fields: good.Fields})
	if !errors.Is(err, db.ErrPasswordRejected) {
		t.Errorf("without a password: %v", err)
	}
}

// One line that says what is wrong, and nothing else about the connection.
func TestFailuresAreShort(t *testing.T) {
	good := good(t)
	for want, target := range map[string]db.Target{
		"refused": with(good, "port", closedPort(t)), "no such host": with(good, "host", "no-such-host.invalid"),
		"65535": with(good, "port", "99999"), "no such file": with(good, "host", t.TempDir()),
		"TLS": with(good, "tls", "true"), "does not exist": with(good, "database", "no_such_database"),
	} {
		_, err := Adapter{}.Open(t.Context(), target)
		if text := fmt.Sprint(err); !strings.Contains(text, want) || strings.Contains(text, "\n") || strings.Contains(text, "sslmode") {
			t.Errorf("got %q, want %q", text, want)
		}
	}
}

// Whatever is in the settings, it stays in its place.
func TestAwkwardSettings(t *testing.T) {
	good := good(t)
	for _, text := range []string{`it's`, `a\`, `a b`, `x' host='y`, "é", `"q"`} {
		target := with(good, "user", text)
		if _, err := (Adapter{}).Open(t.Context(), target); !errors.Is(err, db.ErrPasswordRejected) || !strings.Contains(err.Error(), text) {
			t.Errorf("user %q: %v", text, err)
		}
		target = with(good, "database", text)
		if _, err := (Adapter{}).Open(t.Context(), target); err == nil || !strings.Contains(err.Error(), text) || !strings.Contains(err.Error(), "does not exist") {
			t.Errorf("database %q: %v", text, err)
		}
	}
}

// pretender is a server that lets everyone in, for what the real one in the tests
// can't do. It notes how each client came.
type pretender struct {
	net.Listener
	mu       sync.Mutex
	arrivals []map[string]string // what a client asked for; "encrypted" says how
}

func pretend(t *testing.T, network, address string, encrypted *tls.Config) *pretender {
	t.Helper()
	listener, err := net.Listen(network, address)
	if err != nil {
		t.Fatal(err)
	}
	p := &pretender{Listener: listener}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go p.serve(conn, encrypted)
		}
	}()
	return p
}

func (p *pretender) serve(conn net.Conn, encrypted *tls.Config) {
	defer func() { _ = conn.Close() }()
	how := "no"
	for {
		client := pgproto3.NewBackend(conn, conn)
		message, err := client.ReceiveStartupMessage()
		if err != nil {
			return
		}
		switch message := message.(type) {
		case *pgproto3.SSLRequest:
			if encrypted == nil {
				_, _ = conn.Write([]byte("N"))
				continue
			}
			_, _ = conn.Write([]byte("S"))
			conn, how = tls.Server(conn, encrypted), "yes"
		case *pgproto3.StartupMessage:
			asked := maps.Clone(message.Parameters)
			asked["encrypted"] = how
			p.mu.Lock()
			p.arrivals = append(p.arrivals, asked)
			p.mu.Unlock()
			client.Send(&pgproto3.AuthenticationOk{})
			client.Send(&pgproto3.BackendKeyData{ProcessID: 1, SecretKey: []byte{1, 2, 3, 4}})
			client.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			_ = client.Flush()
			_, _ = client.Receive() // until it leaves
			return
		default:
			return
		}
	}
}

func (p *pretender) last() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.arrivals) == 0 {
		return nil
	}
	return p.arrivals[len(p.arrivals)-1]
}

func (p *pretender) target(tls string) db.Target {
	host, port, _ := net.SplitHostPort(p.Addr().String())
	return with(db.Target{}, "host", host, "port", port, "user", "x", "database", "d", "tls", tls)
}

// "true" must really check the certificate, and only "preferred" does without one.
func TestTLSModes(t *testing.T) {
	certified := httptest.NewUnstartedServer(nil)
	certified.StartTLS()
	defer certified.Close()
	secure := pretend(t, "tcp", "127.0.0.1:0", &tls.Config{Certificates: certified.TLS.Certificates}) //nolint:gosec // only for tests
	plain := pretend(t, "tcp", "127.0.0.1:0", nil)
	for _, tt := range []struct {
		mode      string
		server    *pretender
		encrypted string
		problem   string
	}{
		{"preferred", secure, "yes", ""}, {"skip-verify", secure, "yes", ""}, {"false", secure, "no", ""}, {"true", secure, "", "certificate"},
		{"preferred", plain, "no", ""}, {"skip-verify", plain, "", "TLS"}, {"false", plain, "no", ""}, {"true", plain, "", "TLS"},
	} {
		tt.server.mu.Lock()
		tt.server.arrivals = nil
		tt.server.mu.Unlock()
		opened, err := Adapter{}.Open(t.Context(), tt.server.target(tt.mode))
		if err == nil {
			_ = opened.Close()
		}
		if (tt.problem == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tt.problem) {
			t.Errorf("tls %s: %v, want %q", tt.mode, err, tt.problem)
		}
		if got := tt.server.last()["encrypted"]; got != tt.encrypted {
			t.Errorf("tls %s: encrypted %q, want %q", tt.mode, got, tt.encrypted)
		}
	}
	// A server can want other characters, and the texts we show are UTF-8.
	open(t, plain.target("false"))
	if got := plain.last(); got["client_encoding"] != "UTF8" || got["application_name"] != "nvsql" || got["user"] != "x" || got["database"] != "d" {
		t.Errorf("asked for %v", got)
	}
}

// On the same machine, PostgreSQL is often only reached through a socket.
func TestSocketFolder(t *testing.T) {
	folder := t.TempDir()
	p := pretend(t, "unix", filepath.Join(folder, ".s.PGSQL.5432"), nil)
	for _, mode := range []string{"preferred", "true"} { // there is nobody in between
		opened, err := Adapter{}.Open(t.Context(), with(db.Target{}, "host", folder, "port", "5432", "user", "x", "tls", mode))
		if err != nil {
			t.Fatal(err)
		}
		_ = opened.Close()
		if p.last()["user"] != "x" {
			t.Errorf("asked for %v", p.last())
		}
	}
}

// A tunnel whose far end is gone often accepts connections and then says nothing.
func TestSilentServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	for _, mode := range []string{"false", "preferred"} {
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		begin := time.Now()
		_, err = Adapter{}.Open(ctx, with(db.Target{}, "host", host, "port", port, "user", "x", "tls", mode))
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(begin) > time.Second {
			t.Errorf("tls %s: %v after %v", mode, err, time.Since(begin))
		}
	}
}

func TestWhatAsksFirst(t *testing.T) {
	for statement, want := range map[string]bool{
		"select 1": false, "table t": false, "values (1)": false, "show search_path": false, "explain delete from t": false,
		"with x as (select 1) select * from x": false, "select * from t for no key update": false,
		"begin": false, "start transaction": false, "commit": false, "end": false, "rollback": false, "abort": false,
		"savepoint a": false, "release a": false, "set search_path to a": false, "reset all": false,
		"fetch 10 from c": false, "declare c cursor for select 1": false,
		"explain analyze select 1": false, "explain (analyze, buffers) select 1": false,

		"with x as (delete from t returning *) select * from x": true, "with x as (select 1) merge into t using x on true when matched then delete": true,
		"select * into u from t": true, "with x as (select 1) select * into u from x": true, "select 1 as a into temp u": true,
		"explain analyze delete from t": true, "explain (analyze) update t set a = 1": true, "explain (verbose, analyze) delete from t": true,
		"explain analyze create table u as select 1": true, "explain analyze merge into t using u on true when matched then delete": true,
		"explain analyze execute p": true, "explain analyze select 1 into u": true,
		"do $$ begin end $$": true, "call p()": true, "copy t to '/tmp/x'": true, "copy t from '/tmp/x'": true, "execute p": true,
		"merge into t using u on true when matched then delete": true, "truncate t": true, "refresh materialized view v": true,
		"commit prepared 'x'": true, "rollback prepared 'x'": true, "prepare transaction 'x'": true, "discard all": true,
		"vacuum": true, "alter system set a = 1": true, "notify a": true, "create table t (a int)": true,
	} {
		if got := sqltext.Changes(statement, syntax); got != want {
			t.Errorf("%s: %v", statement, got)
		}
	}
}

// The history must not keep these.
func TestStatementsWithPasswords(t *testing.T) {
	for statement, want := range map[string]bool{
		"create role a login password 'x'":                                    true,
		"ALTER USER a WITH ENCRYPTED PASSWORD 'x'":                            true,
		"alter role a password $$x$$":                                         true,
		"do $$ begin execute 'alter role a password ''x'''; end $$":           true,
		"do $a$ begin alter role a password 'x'; end $a$":                     true,
		"create user mapping for a server s options (user 'b', password 'x')": true,
		"create subscription s connection 'host=a password=x' publication p":  true,
		"select * from dblink('host=a password=x', 'select 1') as t (a int)":  true,
		"select crypt('x', gen_salt('bf'))":                                   true,
		"select pgp_sym_decrypt(card, 'x') from cards":                        true,
		"set password_encryption = 'scram-sha-256'":                           true, // it has the word, and a text
		"select id, password from users where id = 7":                         false,
		"select * from orders where state = 'open' /* the big ones */":        false,
		"do $$ begin perform 1; end $$":                                       false,
	} {
		if got := sqltext.Secret(statement, syntax); got != want {
			t.Errorf("%s: %v", statement, got)
		}
	}
}

// Functions we call familiar have to exist, and must do nothing but give a value.
func TestFunctionsAreFamiliar(t *testing.T) {
	s := server(t)
	volatile := map[string]bool{}
	rows := s.first(t, "select proname, bool_or(provolatile = 'v') from pg_proc where pronamespace = 'pg_catalog'::regnamespace group by 1", db.Limit{Rows: 1 << 20, Bytes: 1 << 30}).Rows
	for _, row := range rows {
		volatile[row[0].Text] = row[1].Text == "true"
	}
	if len(rows) < 1000 || len(functions) < 50 || len(familiar) < 50 {
		t.Fatalf("only %d functions, and we know %d", len(rows), len(functions)+len(familiar))
	}
	harmless := []string{"clock_timestamp", "gen_random_uuid", "random", "timeofday", "pg_relation_size", "pg_table_size", "pg_indexes_size", "pg_total_relation_size", "pg_database_size", "currval", "lastval"}
	for _, name := range slices.Concat(functions, familiar) {
		changes, known := volatile[name]
		if changes && !slices.Contains(harmless, name) {
			t.Errorf("%s may do something", name)
		}
		if !known && !slices.Contains(grammatical, name) {
			t.Errorf("%s doesn't exist", name)
		}
	}
	for _, name := range []string{"nextval", "setval", "pg_sleep", "pg_advisory_lock", "lo_import", "pg_terminate_backend", "set_config", "dblink", "query_to_xml"} {
		if sqltext.Unfamiliar("select "+name+"(1)", syntax) == "" {
			t.Errorf("%s passes", name)
		}
	}
}
