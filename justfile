# pure Go only: static binary, no C toolchain needed
export CGO_ENABLED := "0"

#list recipes
default:
	@just --list

run *args:
	go run ./cmd/nvsql {{args}}

build:
	go build -o build/ ./cmd/nvsql

# build the archives of a release into dist/, as GitHub does for a tag
dist:
	./scripts/dist.sh

# the package for Arch Linux: just aur update, after a release; just aur commit
aur *args:
	./scripts/aur.sh {{args}}

test:
	go test ./...

# like test, but fail instead of skip when the test database is not running
test-all:
	NVSQL_REQUIRE_DB=1 go test -count=1 ./...

# test-all as CI does it, with the race detector where things run at once; needs a C
# compiler. Without C headers, zig will do: just cc="zig cc -target x86_64-linux-gnu.2.36" test-race
cc := "cc"
test-race:
	CC="{{cc}}" NVSQL_REQUIRE_DB=1 ./scripts/test.sh

# before a release: random tests for longer, with new seeds: just test-long 5m 30s
test-long *args:
	./scripts/test-long.sh {{args}}

lint:
	go vet ./...
	golangci-lint run

# known vulnerabilities in what we use; CI looks every day
vulnerabilities:
	./scripts/vulnerabilities.sh

fix:
	go fix ./...

# break the code on purpose, and see whether a test notices; tools/mutate.py says how
mutate breaks:
	./tools/mutate.py {{breaks}}

# play keys into the real app and print its screens; tools/drive.lua says how
drive config steps: build
	nvim --clean -l tools/drive.lua {{config}} {{steps}}

# start a throwaway MySQL on port 3399 and PostgreSQL on 3398 for the tests; their data
# lives in memory. For another version: just postgres=15 test-db
postgres := "19"
test-db:
	docker run --rm --detach --name nvsql-test-mysql \
		--publish 127.0.0.1:3399:3306 --tmpfs /var/lib/mysql \
		--env MYSQL_ROOT_PASSWORD=nvsql-test --env MYSQL_DATABASE=nvsql_test \
		mysql:8.0
	docker run --rm --detach --name nvsql-test-postgres \
		--publish 127.0.0.1:3398:5432 --tmpfs /pgdata --env PGDATA=/pgdata \
		--env POSTGRES_PASSWORD=nvsql-test --env POSTGRES_DB=nvsql_test \
		postgres:{{postgres}}

# stop them and forget their data; it doesn't matter if one isn't there
test-db-stop:
	-docker stop nvsql-test-mysql
	-docker stop nvsql-test-postgres

# try nvsql on an invented bookshop, apart from your own settings; needs test-db: just demo light postgres
demo theme="dark" database="mysql":
	./scripts/demo.sh {{theme}} {{database}}

# take the README's pictures on Hyprland; --annotate opens them in satty
screenshots *args:
	./scripts/screenshots.sh {{args}}
