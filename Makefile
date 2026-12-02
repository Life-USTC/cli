VERSION ?= dev
LDFLAGS := -ldflags "-X github.com/Life-USTC/CLI/internal/cmd/root.version=$(VERSION)"

.PHONY: build clean test lint vet install generate

build: generate
	go build $(LDFLAGS) -o life-ustc ./cmd/life-ustc

clean:
	rm -f life-ustc
	rm -rf dist/

test:
	go run ./internal/specification/cmd/evidence $(SPEC_EVIDENCE_ARGS)

lint:
	golangci-lint run ./...

vet:
	go vet ./...

install: generate
	go install $(LDFLAGS) ./cmd/life-ustc

generate:
	go run ./internal/cmd/apicmd/genpaths
