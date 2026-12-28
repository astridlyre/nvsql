# pure Go only: static binary, no C toolchain needed
export CGO_ENABLED := "0"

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
