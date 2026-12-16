.PHONY: check fmt vet test cli app dev frontend windows release-linux release-windows release

UNAME_S := $(shell uname -s)
ifeq ($(UNAME_S),Linux)
  GO_TAGS := -tags gtk3
  GO_PROD_TAGS := -tags gtk3,production
else
  GO_TAGS :=
  GO_PROD_TAGS := -tags production
endif

check: frontend fmt vet test windows

frontend:
	npm --prefix frontend run check
	npm --prefix frontend run build

fmt:
	@test -z "$$(gofmt -l .)" || (gofmt -l .; exit 1)

vet:
	go vet $(GO_TAGS) ./...

test:
	go test $(GO_TAGS) -race ./...

cli:
	go build -o build/zl-cli ./cmd/zl-cli

app: frontend
	go build $(GO_PROD_TAGS) -o build/zlauncher ./cmd/zlauncher

dev: frontend
	ZLAUNCHER_ROOT=$(CURDIR)/build/data go run $(GO_TAGS) ./cmd/zlauncher

windows: frontend
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...

release-linux: frontend
	mkdir -p build
	go build -tags gtk3,production -ldflags "-s -w" -o build/zlauncher ./cmd/zlauncher
	tar -C build -czf build/zlauncher-linux-amd64.tar.gz zlauncher

release-windows: frontend
	mkdir -p build
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags production -ldflags "-s -w -H windowsgui" -o build/zlauncher.exe ./cmd/zlauncher

release: release-linux release-windows
