.PHONY: build run components test check package

VERSION ?= $(patsubst v%,%,$(shell git describe --tags --match 'v[0-9]*' --always --dirty 2>/dev/null || printf '%s' dev))
OUTPUT ?= bin/vl$(shell go env GOEXE)
GO_PACKAGES = ./cmd/... ./internal/...

build:
	go build -trimpath -ldflags="-s -w -X main.buildVersion=$(VERSION)" -o "$(OUTPUT)" ./cmd/vl

package:
	bash scripts/package-release.sh "$(VERSION)"

run:
	go run ./cmd/vl

components:
	go run -tags vl_dev ./internal/dev/components $(ARGS)

test:
	go test -tags vl_dev $(GO_PACKAGES)

check:
	go vet -tags vl_dev $(GO_PACKAGES)
	go test -race -tags vl_dev $(GO_PACKAGES)
