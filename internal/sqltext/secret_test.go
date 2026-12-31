package sqltext

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func TestSecret(t *testing.T) {
	syntax := mysql
	syntax.Secret = []string{"password", "identified"}
	for statement, want := range map[string]bool{
		"create user a identified by 'x'":             true,
		"ALTER USER a IDENTIFIED BY \"x\"":            true,
		"set password = 'x'":                          true,
		"update users set `password` = 'x'":           true,
		"update users set password_hash = 'x'":        true,
		"/*!50000 create user a identified by 'x' */": true,
		"create user a /*!80000 identified by 'x' */": true,
		"create user a identified by 'x":              true, // half finished
		"select password from users":                  false,
		"select * from users where name = 'password'": false,
		"select 1 -- the password is 'x'":             true, // comments are kept too
		"select 'a'":                                  false,
		"":                                            false,
	} {
		if got := Secret(statement, syntax); got != want {
			t.Errorf("%q: %v", statement, got)
		}
	}
}

// People name columns in many ways, and an adapter adds the words of its database.
func TestCommonSecrets(t *testing.T) {
	syntax := mysql
	syntax.Secret = append([]string{"=program"}, CommonSecrets...)
	for name, want := range map[string]bool{
		"password": true, "passwd": true, "db_pwd": true, "passphrase": true, "passcode": true, "client_secret": true,
		"api_token": true, "accessToken": true, "api_key": true, "apiKey": true, "private_key": true, "PrivateKey": true,
		"access_key_id": true, "credentials": true, "program": true,
		"author": false, "key": false, "primary_key": false, "passenger": false, "bypass": false, "secretary": true, // when in doubt
		"programs": false, "monkey": false, "keyword": false, "authorized": false,
	} {
		statement := "update t set " + name + " = 'x'"
		if got := Secret(statement, syntax); got != want {
			t.Errorf("%s: %v", statement, got)
		}
	}
}

// The history puts a delimiter behind a statement. It must stay the same one.
func TestPiecesStayWhole(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 9)) //nolint:gosec // only makes up text
	parts := []string{"select 1", ";", "\n", "\n\n", " ", "-- c\n", "-- c", "# d\n", "/* c; */", "/*!50100 run; me */", "'a;b'", "`n`", "begin ", "end", "create procedure p() ", "create ", "case ", "x"}
	for range 30000 {
		var b strings.Builder
		for range 1 + random.IntN(10) {
			b.WriteString(parts[random.IntN(len(parts))])
		}
		for _, piece := range Pieces(b.String()+"\n", mysql) {
			text := "select 0;\n\n" + piece.Text + ";\nselect 2;"
			got := Pieces(text, mysql)
			if whole(piece.Text) && (len(got) != 3 || got[1].Text != piece.Text) {
				t.Fatalf("%q became %+v", piece.Text, got)
			}
		}
	}
}

// whole says whether a statement has all of its quotes and blocks. Nothing that
// follows one without them could be told from it.
func whole(statement string) bool {
	for _, token := range Tokens(statement, mysql) {
		if token.Open {
			return false
		}
	}
	return len(Pieces(statement+";\nselect 2", mysql)) == 2
}
