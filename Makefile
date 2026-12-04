.PHONY: check fmt lint test build

check: fmt lint test build

fmt:
	test -z "$$(gofmt -l cmd internal)"

lint:
	go vet ./...
	golangci-lint run ./...

test:
	go test -race ./...

build:
	go build ./...
