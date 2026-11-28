.PHONY: fetch build test

export CGO_ENABLED := 0

fetch:
	python3 scripts/fetch-clis.py

build: fetch
	go build -trimpath -ldflags "-s -w" -o dist/mcpager ./cmd/mcpager

test: fetch
	go test ./...
