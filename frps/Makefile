.PHONY: build test lint release

build:
	go build -o bin/frps ./cmd/frps

test:
	go test ./internal/...

lint:
	go vet ./...

release:
	GOOS=linux  GOARCH=amd64 go build -o bin/frps-linux-amd64  ./cmd/frps
	GOOS=linux  GOARCH=arm64 go build -o bin/frps-linux-arm64  ./cmd/frps
	GOOS=darwin GOARCH=arm64 go build -o bin/frps-darwin-arm64 ./cmd/frps
