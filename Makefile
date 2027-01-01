VERSION ?= dev
LDFLAGS := -ldflags "-X github.com/Life-USTC/CLI/internal/cmd/root.version=$(VERSION)"
GO_BUILD_FLAGS := -trimpath -mod=readonly $(LDFLAGS)

# Git worktrees have a .git file. Tell Go where to read the checkout
# revision so local builds can identify the exact executable in doctor.
ifneq ($(wildcard .git),)
build install: export GIT_DIR := $(shell git rev-parse --absolute-git-dir)
build install: export GIT_WORK_TREE := $(CURDIR)
endif

.PHONY: build clean test lint vet install generate

build: generate
	go build $(GO_BUILD_FLAGS) -o life-ustc ./cmd/life-ustc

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
	go install $(GO_BUILD_FLAGS) ./cmd/life-ustc
	@echo 'Run life-ustc doctor to check the active PATH entry and version.'

generate:
	go run ./internal/cmd/apicmd/genpaths
