#list recipes
default:
	@just --list

run *args:
	go run ./cmd/nvsql {{args}}

build:
	go build -o build/ ./cmd/nvsql

test:
	go test ./...

lint:
	go vet ./...
	golangci-lint run

fix:
	go fix ./...
