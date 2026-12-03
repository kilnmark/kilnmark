VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.0.0-dev)
LDFLAGS := -s -w -X kilnmark.dev/kilnmark/internal/version.Version=$(VERSION)

.PHONY: build test vet fmt tidy clean e2e

build:
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/kilnmark ./cmd/kilnmark
	ln -sf kilnmark bin/km

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -s -w .

tidy:
	go mod tidy

clean:
	rm -rf bin dist

e2e: build
	scripts/e2e.sh bin/kilnmark
