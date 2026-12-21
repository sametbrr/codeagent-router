.PHONY: build install install-skill test clean

BINARY_NAME=codeagent-router
BUILD_DIR=bin
INSTALL_DIR?=$(HOME)/.local/bin
VERSION?=0.3.0
LDFLAGS=-ldflags "-s -w -X main.version=$(VERSION)"

build:
	go build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/codeagent-router

install:
	mkdir -p $(INSTALL_DIR)
	go build $(LDFLAGS) -o $(INSTALL_DIR)/$(BINARY_NAME) ./cmd/codeagent-router

# Links the agent skill for Codex and other Agent Skills clients, and for Claude Code
install-skill:
	mkdir -p $(HOME)/.agents/skills $(HOME)/.claude/skills
	ln -sfn $(CURDIR)/skills/codeagent-router $(HOME)/.agents/skills/codeagent-router
	ln -sfn $(CURDIR)/skills/codeagent-router $(HOME)/.claude/skills/codeagent-router

test:
	go test ./...

clean:
	rm -rf $(BUILD_DIR)
