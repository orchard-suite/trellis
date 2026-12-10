SHELL := /bin/bash
VERSION := $(shell cut -d' ' -f1 VERSION)
LDFLAGS := -s -w -X main.version=$(VERSION)
IMAGE := ghcr.io/orchard-suite/trellis
CONFIG ?= trellis.config.yaml
BRANCH ?=

.PHONY: check test build install docker run once land aprl

# Everything that must pass before a commit: format, vet, every test, and
# trellis's own checkout judged by the packs it ships. It runs here before
# a commit lands, and in CI before every release.
check:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; echo "gofmt: the files above need formatting" >&2; exit 1; }
	go vet ./...
	go test ./...
	go run ./cmd/trellis check -dir . -packs build,interfaces -fail-on high
	go run ./cmd/trellis test -packs-dir deploy/kubernetes/packs

test:
	go test ./...

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/trellis ./cmd/trellis

# The CLI into ~/.local/bin, from this checkout.
install: build
	mkdir -p $(HOME)/.local/bin
	install -m 0755 dist/trellis $(HOME)/.local/bin/trellis

docker:
	docker build --platform linux/amd64 -t $(IMAGE):$(VERSION) .

# A local board on the config's ports, for a config such as the one in
# README.md (sign_in: { mode: open } on a laptop).
run: build
	TUF_ROOT=$${TUF_ROOT:-/tmp/trellis-tuf} ./dist/trellis serve -config $(CONFIG)

# One pass of the board, printed, no server.
once: build
	TUF_ROOT=$${TUF_ROOT:-/tmp/trellis-tuf} ./dist/trellis once -config $(CONFIG)

# The Azure Proactive Resiliency Library the azure_aprl source carries,
# made again from the commit library.json names, or from APRL_COMMIT to
# move to another. The library publishes no tags, so a commit is its
# version: git fetches exactly that commit into out/aprl and checks every
# object's hash.
APRL_REPO := https://github.com/Azure/Azure-Proactive-Resiliency-Library-v2.git
APRL_COMMIT ?= $(shell sed -n 's/.*"commit": "\([0-9a-f]*\)".*/\1/p' internal/sources/aprl/library.json)
aprl:
	mkdir -p out/aprl
	git -C out/aprl init -q
	git -C out/aprl fetch -q --depth 1 $(APRL_REPO) $(APRL_COMMIT)
	git -C out/aprl checkout -q --force FETCH_HEAD
	go run ./internal/sources/aprl/generate -checkout out/aprl -commit $(APRL_COMMIT) -out internal/sources/aprl/library.json

# Lands main: release-damnit land runs the config's check (make check) on
# exactly what lands and signs its proof, which the release verifies. From a
# worktree: make land BRANCH=<branch>.
land:
	release-damnit land $(BRANCH)
