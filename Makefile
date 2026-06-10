VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GOBIN   ?= $(shell go env GOBIN)
ifeq ($(GOBIN),)
GOBIN := $(shell go env GOPATH)/bin
endif
SKILL_DIR ?= $(HOME)/.claude/skills/voice-mode

LDFLAGS := -X main.version=$(VERSION)

.PHONY: build install test clean

build:
	go build -ldflags "$(LDFLAGS)" -o voice-mode ./cmd/voice-mode

install:
	go install -ldflags "$(LDFLAGS)" ./cmd/voice-mode
	@echo "Installed voice-mode -> $(GOBIN)/voice-mode"
	rm -rf "$(SKILL_DIR)"
	mkdir -p "$(SKILL_DIR)"
	cp -R skill/. "$(SKILL_DIR)/"
	chmod +x "$(SKILL_DIR)"/*.sh
	@echo "Installed skill     -> $(SKILL_DIR)"

test:
	go test ./...

clean:
	rm -f voice-mode
