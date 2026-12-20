.PHONY: check fmt vet test cli app dev frontend windows release-linux release-windows release

UNAME_S := $(shell uname -s)
ifeq ($(UNAME_S),Linux)
  GO_TAGS := -tags gtk3
  GO_PROD_TAGS := -tags gtk3,production
else
  GO_TAGS :=
  GO_PROD_TAGS := -tags production
endif

# Windows resource versions must be numeric: drop the leading "v" from the latest tag.
VERSION ?= $(patsubst v%,%,$(shell git describe --tags --abbrev=0 2>/dev/null || echo 0.0.0))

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
	cd cmd/zlauncher && go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --manifest none \
		--product-name zlauncher --file-description zlauncher --original-filename zlauncher.exe \
		--copyright "Copyright (c) 2026 Rafael Souza" \
		--product-version $(VERSION) --file-version $(VERSION)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags production -ldflags "-s -w -H windowsgui" -o build/zlauncher.exe ./cmd/zlauncher

release: release-linux release-windows
