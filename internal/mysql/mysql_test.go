package mysql

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	driver "github.com/go-sql-driver/mysql"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/db/dbtest"
	"flat9.dev/nvsql/internal/sqltext"
)

// server returns the throwaway MySQL that "just test-db" starts. Without it the
// test is skipped, or fails if NVSQL_REQUIRE_DB is set.
func server(t *testing.T) db.Target {
	t.Helper()
	conn, err := net.DialTimeout("tcp", "127.0.0.1:3399", time.Second)
	if err == nil {
		defer func() { _ = conn.Close() }()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, err = io.ReadFull(conn, make([]byte, 5)) // MySQL greets first
	}
	if err != nil {
		if os.Getenv("NVSQL_REQUIRE_DB") != "" {
			t.Fatalf("no test database, run: just test-db (%v)", err)
		}
		t.Skipf("no test database, run: just test-db (%v)", err)
	}
	return with(db.Target{Password: db.NewSecret("nvsql-test")},
		"host", "127.0.0.1", "port", "3399", "user", "root", "database", "nvsql_test", "tls", "preferred")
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

func TestDescription(t *testing.T) { dbtest.Describes(t, Adapter{}) }

func TestContract(t *testing.T) {
	good := server(t)
	dbtest.Run(t, dbtest.Subject{Adapter: Adapter{}, Good: good, Broken: map[string]db.Target{
		"nobody listens":   with(good, "port", closedPort(t)),
		"unknown host":     with(good, "host", "no-such-host.invalid"),
		"unknown database": with(good, "database", "no_such_database"),
	}, Objects: map[db.ObjectKind]string{
		db.Procedure: "create procedure %s(in a int)\nbegin\n  select a;\n  select 2;\nend",
		db.Event:     "create event %s on schedule every 1 day starts '2040-01-02 03:04:05' disable do select 1",
	}, Filled: "(auto_id bigint auto_increment primary key, n int not null default 3, at timestamp default current_timestamp on update current_timestamp, auto_twice int generated always as (n * 2) virtual, auto_kept int generated always as (n * 3) stored)",
		Slow: "select sleep(20)", Endless: "select /*+ no_bnl() */ a.help_topic_id from mysql.help_topic a, mysql.help_topic b, mysql.help_topic c, mysql.help_topic d",
		Values: map[string]db.Value{
			"select null":                             {},
			"select ''":                               {Kind: db.Text},
			"select 'é日👍'":                            {Kind: db.Text, Text: "é日👍"},
			"select 18446744073709551615":             {Kind: db.Number, Text: "18446744073709551615"},
			"select cast(1.10 as decimal(5,2))":       {Kind: db.Number, Text: "1.10"},
			"select cast(0.1 as float)":               {Kind: db.Number, Text: "0.1"},
			"select 0.1e0 + 0.2e0":                    {Kind: db.Number, Text: "0.30000000000000004"},
			"select 12345678e0":                       {Kind: db.Number, Text: "12345678"},
			"select 1e100":                            {Kind: db.Number, Text: "1e+100"},
			"select timestamp'2024-01-02 03:04:05.6'": {Kind: db.Text, Text: "2024-01-02 03:04:05.6"},
			"select json_object('a', 1)":              {Kind: db.Text, Text: `{"a": 1}`},
			"select x'00ff'":                          {Kind: db.Binary, Text: "\x00\xff"},
			"select cast(1 as year)":                  {Kind: db.Number, Text: "2001"},
		}})
}

func TestBitColumns(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	for _, statement := range []string{"create temporary table bits (a bit(1), b bit(12))", "insert into bits values (1, 2049)"} {
		if _, err := session.Run(t.Context(), statement, db.Limit{}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := session.Run(t.Context(), "select a, b from bits", db.Limit{Rows: 5, Bytes: 100})
	want := []db.Value{{Kind: db.Number, Text: "1"}, {Kind: db.Number, Text: "2049"}}
	if err != nil || len(got.Rows) != 1 || !slices.Equal(got.Rows[0], want) {
		t.Errorf("got %+v, error %v", got, err)
	}
}

// Asking for the number of rows behind the user's back would wipe these.
func TestWarningsSurvive(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	var got db.Result
	for _, statement := range []string{"create temporary table tiny (a tinyint)", "insert ignore into tiny values (999)", "show warnings"} {
		if got, err = session.Run(t.Context(), statement, db.Limit{Rows: 9, Bytes: 999}); err != nil {
			t.Fatal(err)
		}
		if _, err := session.(db.Transactor).Transaction(t.Context()); err != nil { // asked after every statement
			t.Fatal(err)
		}
	}
	if len(got.Rows) != 1 {
		t.Errorf("warnings: %+v", got)
	}
}

func TestLostSession(t *testing.T) {
	open := func() db.Session {
		session, err := Adapter{}.Open(t.Context(), server(t))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		return session
	}
	victim, killer := open(), open()
	id, err := victim.Run(t.Context(), "select connection_id()", db.Limit{Rows: 1, Bytes: 100})
	if err != nil || len(id.Rows) != 1 {
		t.Fatalf("%+v, %v", id, err)
	}
	time.AfterFunc(100*time.Millisecond, func() { _, _ = killer.Run(t.Context(), "kill "+id.Rows[0][0].Text, db.Limit{}) })
	for _, statement := range []string{"select sleep(5)", "select 1"} {
		if _, err := victim.Run(t.Context(), statement, db.Limit{Rows: 1, Bytes: 100}); !errors.Is(err, db.ErrSessionLost) {
			t.Errorf("%s: error = %v", statement, err)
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
	session, err := Adapter{}.Open(t.Context(), with(server(t), "database", ""))
	if err != nil {
		t.Fatal(err)
	}
	_ = session.Close()
}

// "true" must really check the certificate; the test server's is self-signed.
func TestTLSModes(t *testing.T) {
	good := server(t)
	// Without encryption it only works once the server knows the password, so that is last.
	for _, tt := range [][2]string{{"preferred", ""}, {"skip-verify", ""}, {"true", "certificate"}, {"false", ""}} {
		mode, wantErr := tt[0], tt[1]
		session, err := Adapter{}.Open(t.Context(), with(good, "tls", mode))
		if err == nil {
			_ = session.Close()
		}
		if (wantErr == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), wantErr) {
			t.Errorf("tls %s: error = %v, want %q", mode, err, wantErr)
		}
	}
}

// A tunnel whose far end is gone often accepts connections and then says
// nothing. Giving up must not have to wait for it.
func TestSilentServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }()
		}
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	target := with(db.Target{}, "host", host, "port", port, "user", "x", "tls", "false")

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	begin := time.Now()
	_, err = Adapter{}.Open(ctx, target)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want a timeout", err)
	}
	if took := time.Since(begin); took > time.Second {
		t.Errorf("took %v", took)
	}
}

// The driver logs to stderr by default, which would scribble over the TUI. A
// server that hangs up in the middle of its greeting makes it log.
func TestDriverPrintsNothing(t *testing.T) {
	var printed bytes.Buffer
	if err := driver.SetLogger(log.New(&printed, "", 0)); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte{0x4a, 0, 0, 0, 10})
			_ = conn.Close()
		}
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	fields := map[string]string{"host": host, "port": port, "user": "x", "tls": "false"}

	// First make sure that this really makes the driver talk.
	loud := driver.NewConfig()
	loud.Net, loud.Addr = "tcp", listener.Addr().String()
	connector, err := driver.NewConnector(loud)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connector.Connect(t.Context()); err == nil || printed.Len() == 0 {
		t.Fatalf("the setup does not make the driver log (error %v)", err)
	}

	printed.Reset()
	if _, err := (Adapter{}).Open(t.Context(), db.Target{Fields: fields}); err == nil {
		t.Error("no error")
	}
	if printed.Len() > 0 {
		t.Errorf("printed %q", printed.String())
	}
}

// MySQL hangs up on idle sessions, and says so when they come back.
func TestIdleTooLong(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	if _, err := session.Run(t.Context(), "set session wait_timeout = 1", db.Limit{}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if _, err := session.Run(t.Context(), "select 1", db.Limit{Rows: 1, Bytes: 100}); !errors.Is(err, db.ErrSessionLost) {
		t.Errorf("error = %v", err)
	}
}

// "use" changes what names without a database mean.
func TestSchemaFollowsUse(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	for _, name := range []string{"nvsql_test", "mysql"} {
		if _, err := session.Run(t.Context(), "use "+name, db.Limit{}); err != nil {
			t.Fatal(err)
		}
		lister, ok := session.(db.Lister)
		if !ok {
			t.Fatal("lists nothing")
		}
		schema, err := lister.Schema(t.Context())
		if err != nil || schema.Current != name {
			t.Errorf("current %q, %v; want %q", schema.Current, err, name)
		}
	}
}

func TestIsLister(t *testing.T) {
	if _, ok := any(&session{}).(db.Lister); !ok {
		t.Error("lists nothing")
	}
	if _, ok := any(&session{}).(db.Inspector); !ok {
		t.Error("can't inspect")
	}
}

// Whoever may run a procedure sees its name, but not always its code.
func TestProcedures(t *testing.T) {
	good := server(t)
	admin, err := Adapter{}.Open(t.Context(), good)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close() }()
	name := fmt.Sprintf("hidden_%d", time.Now().UnixNano())
	user := name[len(name)-12:]
	for _, statement := range []string{
		"create procedure " + name + "() select 1",
		"create user '" + user + "' identified by 'nvsql-test'",
		"grant execute on procedure nvsql_test." + name + " to '" + user + "'",
	} {
		if _, err := admin.Run(t.Context(), statement, db.Limit{}); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	defer func() {
		_, _ = admin.Run(context.Background(), "drop user '"+user+"'", db.Limit{})
		_, _ = admin.Run(context.Background(), "drop procedure "+name, db.Limit{})
	}()

	guest, err := Adapter{}.Open(t.Context(), with(good, "user", user))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = guest.Close() }()
	schema, err := guest.(db.Lister).Schema(t.Context())
	object := db.Object{Namespace: "nvsql_test", Kind: db.Procedure, Name: name}
	if err != nil || !slices.Contains(schema.Objects, object) {
		t.Fatalf("not listed: %+v, %v", schema.Objects, err)
	}
	// MySQL comes with functions. They are something else.
	all, err := admin.(db.Lister).Schema(t.Context())
	names := map[string]bool{}
	for _, object := range all.Objects {
		names[object.Namespace+"."+object.Name] = true
	}
	if err != nil || !names["sys.table_exists"] || names["sys.version_major"] {
		t.Errorf("listed %v, %v", names, err)
	}
	if text, err := guest.(db.Inspector).Definition(t.Context(), object); err == nil || !strings.Contains(err.Error(), "right") {
		t.Errorf("got %q, %v", text, err)
	}
}

// A server can have more names than we load. What is there must be whole, and
// what is not must be admitted.
func TestTooManyNames(t *testing.T) {
	opened, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	s := opened.(*session)
	t.Cleanup(func() { _ = s.Close() })
	name := fmt.Sprintf("nvsql_too_many_%d", time.Now().UnixNano()) // other test runs may share the server
	run := func(statement string) {
		t.Helper()
		if _, err := s.Run(t.Context(), statement, db.Limit{Rows: 1, Bytes: 100}); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	run("create database " + name)
	t.Cleanup(func() { _, _ = s.pool.Exec("drop database " + name) })
	run("create table " + name + ".a (x int, y int)")
	run("create table " + name + ".b (x int, y int, z int)")
	run("create procedure " + name + ".p() select 1")
	run("create procedure " + name + ".q() select 1")
	conn, err := s.pool.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	for limit, want := range map[int]string{
		1: "",      // even a has more columns than that
		2: "a2",    // just a
		4: "a2",    // part of b, which would look as if it had no z
		5: "a2 b3", // both, and then other databases
	} {
		list, partial, err := tables(t.Context(), conn, name, limit)
		var got []string
		for _, table := range list {
			got = append(got, fmt.Sprint(table.Name, len(table.Columns)))
		}
		if err != nil || !partial || strings.Join(got, " ") != want {
			t.Errorf("limit %d: %q, partial %v, %v; want %q", limit, got, partial, err, want)
		}
	}
	if list, partial, err := objects(t.Context(), conn, 1); err != nil || !partial || len(list) != 1 {
		t.Errorf("one object: %v, partial %v, %v", list, partial, err)
	}
	if schema, err := s.Schema(t.Context()); err != nil || schema.Partial {
		t.Errorf("a small server: partial %v, %v", schema.Partial, err)
	}
	for _, limits := range [][2]int{{5, maxObjects}, {maxColumns, 1}} {
		if schema, err := s.schema(t.Context(), limits[0], limits[1]); err != nil || !schema.Partial {
			t.Errorf("limits %v: partial %v, %v", limits, schema.Partial, err)
		}
	}
}

// Every phrase has to be the start of real SQL. PREPARE only parses, and says
// where it gave up: at the end if more has to follow.
func TestPhrasesAreSQL(t *testing.T) {
	opened, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = opened.Close() }()
	parse := func(sql string) error {
		quoted := strings.ReplaceAll(sql, "'", "''")
		_, err := opened.Run(t.Context(), "prepare nvsql_phrase from '"+quoted+"'", db.Limit{Rows: 1, Bytes: 100})
		var refusal *driver.MySQLError
		if errors.As(err, &refusal) && refusal.Number == 1064 && !strings.Contains(refusal.Message, "near '' at line") {
			return err
		}
		return nil
	}
	dbtest.Phrases(t, syntax, parse)
	dbtest.Snippets(t, syntax, parse)
}

// A deadlock ends the transaction of one side, and only the server knows which.
func TestDeadlockEndsTheTransaction(t *testing.T) {
	table := fmt.Sprintf("deadlock_%d", time.Now().UnixNano())
	var sessions [2]db.Session
	for i := range sessions {
		session, err := Adapter{}.Open(t.Context(), server(t))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = session.Close() }()
		sessions[i] = session
	}
	run := func(session db.Session, statement string) error {
		_, err := session.Run(t.Context(), statement, db.Limit{Rows: 9, Bytes: 999})
		return err
	}
	must := func(session db.Session, statement string) {
		t.Helper()
		if err := run(session, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	must(sessions[0], "create table "+table+" (id int primary key, n int)")
	defer func() {
		_ = run(sessions[0], "rollback")
		_ = run(sessions[1], "rollback")
		must(sessions[0], "drop table "+table)
	}()
	must(sessions[0], "insert into "+table+" values (0, 0), (1, 0)")
	update := func(id int) string { return fmt.Sprintf("update %s set n = n + 1 where id = %d", table, id) }
	for i, session := range sessions {
		must(session, "begin")
		must(session, update(i))
	}
	first := make(chan error, 1)
	go func() { first <- run(sessions[0], update(1)) }()
	time.Sleep(100 * time.Millisecond) // whichever comes first, they block each other
	errs := [2]error{1: run(sessions[1], update(0))}
	errs[0] = <-first
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("no deadlock: %v", errs)
	}
	for i, session := range sessions {
		if open, err := session.(db.Transactor).Transaction(t.Context()); err != nil || (open == db.OpenTransaction) != (errs[i] == nil) {
			t.Errorf("session %d, after %v: open %v, %v", i, errs[i], open, err)
		}
		if errors.Is(errs[i], db.ErrTransactionUndone) != (errs[i] != nil) {
			t.Errorf("session %d doesn't say what became of the transaction: %v", i, errs[i])
		}
	}
}

// The kinds of lines that mysqldump writes.
func TestDumpsLoadCompletely(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	name := fmt.Sprintf("dumped_%d", time.Now().UnixNano())
	run := func(statement string) db.Result {
		t.Helper()
		result, err := session.Run(t.Context(), statement, db.Limit{Rows: 9, Bytes: 9999})
		if err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
		return result
	}
	defer run("drop table if exists " + name)
	dump := strings.ReplaceAll(`-- MySQL dump 10.13
/*!40101 SET @OLD_SQL_MODE=@@SQL_MODE, SQL_MODE='NO_AUTO_VALUE_ON_ZERO' */;
/*!40014 SET FOREIGN_KEY_CHECKS=0 */;
/*!99999 this is for a server from the future */;

DROP TABLE IF EXISTS NAME;
CREATE TABLE NAME (
  id int NOT NULL AUTO_INCREMENT,
  n int DEFAULT NULL,
  PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4
/*!50100 PARTITION BY HASH (id)
PARTITIONS 3 */;

/*!40000 ALTER TABLE NAME DISABLE KEYS */;
INSERT INTO NAME VALUES (0,1),(5,2);
/*!50003 SET sql_mode = 'STRICT_TRANS_TABLES,NO_AUTO_VALUE_ON_ZERO' */ ;
DELIMITER ;;
/*!50003 CREATE*/ /*!50003 TRIGGER NAME_t BEFORE INSERT ON NAME FOR EACH ROW BEGIN
  SET NEW.n = 42;
END */;;
DELIMITER ;
INSERT INTO NAME VALUES (6,1);
/*!40101 SET SQL_MODE=@OLD_SQL_MODE */;
`, "NAME", name)
	for _, piece := range sqltext.Pieces(dump, syntax) {
		run(piece.Text)
	}
	for query, want := range map[string]string{
		"select @@foreign_key_checks": "0",
		"select count(*) from information_schema.partitions where table_name = '" + name + "'": "3",
		"select count(*) from " + name + " where id = 0":                                       "1", // only with that SQL mode
		"select n from " + name + " where id = 6":                                              "42",
		"select @@sql_mode = @OLD_SQL_MODE":                                                    "1",
	} {
		if got := run(query).Rows[0][0].Text; got != want {
			t.Errorf("%s: %s, want %s", query, got, want)
		}
	}
}

// The history must not keep these.
func TestStatementsWithPasswords(t *testing.T) {
	for statement, want := range map[string]bool{
		"CREATE USER 'a'@'%' IDENTIFIED BY 'x'":                             true,
		"create user a identified with caching_sha2_password by \"x\"":      true,
		"ALTER USER USER() IDENTIFIED BY 'x' REPLACE 'y'":                   true,
		"SET PASSWORD FOR a = 'x'":                                          true,
		"CHANGE REPLICATION SOURCE TO SOURCE_USER='a', SOURCE_PASSWORD='x'": true,
		"START REPLICA USER='a' PASSWORD='x'":                               true,
		"CREATE SERVER s FOREIGN DATA WRAPPER mysql OPTIONS (PASSWORD 'x')": true,
		"/*!50003 CREATE USER a IDENTIFIED BY 'x' */":                       true,
		"insert into users (name, password_hash) values ('a', 'x')":         true,
		"select aes_decrypt(card, 'key') from cards":                        true,
		"update t set api_key = 'x'":                                        true,
		"select id, password from users where id = 7":                       false,
		"select * from orders where state = 'open' /* the big ones */":      false,
	} {
		if got := sqltext.Secret(statement, syntax); got != want {
			t.Errorf("%s: %v", statement, got)
		}
	}
}
