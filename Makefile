.PHONY: check fmt vet test cli windows

check: fmt vet test windows

fmt:
	@test -z "$$(gofmt -l .)" || (gofmt -l .; exit 1)

vet:
	go vet ./...

test:
	go test -race ./...

cli:
	go build -o build/zl-cli ./cmd/zl-cli

windows:
	GOOS=windows GOARCH=amd64 go build ./...
