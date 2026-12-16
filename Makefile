.PHONY: check fmt vet test cli app dev frontend windows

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
