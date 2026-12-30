SHELL := /usr/bin/env bash

NPM := npm --prefix web
GO_BUILD := go build -C back -trimpath -ldflags="-s -w"
export CGO_ENABLED := 0

.DEFAULT_GOAL := help

.PHONY: help up down dev-back dev-web lint test fmt tokens probe catalog-docs api-types web binary build deploy-image
.PHONY: build-windows connector connector-windows sdk blocks-wasm

help:
	@echo "Targets:"
	@echo "  up         start MySQL and Mailpit (docker compose)"
	@echo "  down       stop the development environment"
	@echo "  dev-back   run the backend at http://127.0.0.1:3001"
	@echo "  dev-web    run Vite with /api proxied to the backend"
	@echo "  lint       gofmt, go vet, limits, transactions, design tokens, oxlint, web checks, typecheck"
	@echo "  test       Go tests (those that need MySQL run when APHEL_TEST_DATABASE_URL is set)"
	@echo "  fmt        gofmt"
	@echo "  probe      check the platform invariants (no database, failures only)"
	@echo "  tokens     regenerate the design token files"
	@echo "  catalog-docs  regenerate docs/modules/hooks.md, docs/plugins/host-catalog.md and the SDK catalog files"
	@echo "  api-types  generate the web API types from the OpenAPI documents"
	@echo "  web        build the web app and place it for the binary"
	@echo "  build      release build (web + binary at bin/aphel)"
	@echo "  deploy-image  Docker image from a local build (DEPLOY_TAG=aphel:<tag>)"
	@echo "  build-windows  release build for Windows (bin/aphel.exe)"
	@echo "  connector  release build of the local connector agent (connector/)"
	@echo "  connector-windows  the local connector agent for Windows (needs mingw-w64)"
	@echo "  sdk        generate types and build the TypeScript SDK (sdk/typescript)"
	@echo "  blocks-wasm  build the content blocks validator for the browser (web/src/sdk/blocks/aphel_blocks.wasm)"

up:
	docker compose up -d --wait

down:
	docker compose down

web/node_modules: web/package-lock.json
	$(NPM) ci
	@touch $@

dev-back:
	go run -C back ./cmd/aphel serve

dev-web: | web/node_modules
	$(NPM) run dev

lint: | web/node_modules
	@test -z "$$(gofmt -l back | tee /dev/stderr)"
	go vet -C back ./...
	go vet -C back/tools ./...
	go run -C back/tools ./limits
	go run -C back/tools ./transactions
	go run -C back/tools ./tokens -check
	$(NPM) run lint
	$(NPM) run typecheck

test:
	go test -C back ./...
	go test -C back/tools ./...

fmt:
	gofmt -w back

tokens:
	go run -C back/tools ./tokens

probe:
	@go run -C back ./cmd/aphel probe

catalog-docs:
	go run -C back ./cmd/aphel catalog --markdown hooks > docs/modules/hooks.md
	go run -C back ./cmd/aphel catalog --markdown host > docs/plugins/host-catalog.md
	go run -C back ./cmd/aphel catalog --sdk rust > sdk/rust/aphel-plugin-sdk/src/catalog.rs
	go run -C back ./cmd/aphel catalog --sdk js > sdk/js/aphel-plugin-sdk/src/catalog.js
	go run -C back ./cmd/aphel catalog --sdk js-types > sdk/js/aphel-plugin-sdk/src/catalog.d.ts

api-types: | web/node_modules
	$(NPM) run api:types

web: | web/node_modules
	$(NPM) run build
	cp -r web/dist/. back/webapp/dist/

binary:
	$(GO_BUILD) -o ../bin/aphel ./cmd/aphel

build: web binary

DEPLOY_TAG ?= aphel:$(shell git rev-parse --short=8 HEAD)

deploy-image: web
	GOOS=linux GOARCH=amd64 $(GO_BUILD) -o ../docker/bin/amd64/aphel ./cmd/aphel
	docker build --platform linux/amd64 -f docker/Dockerfile.release -t $(DEPLOY_TAG) docker/bin

build-windows: web
	GOOS=windows GOARCH=amd64 $(GO_BUILD) -o ../bin/aphel.exe ./cmd/aphel

connector:
	cargo build --release --manifest-path connector/Cargo.toml

connector-windows:
	cargo build --release --manifest-path connector/Cargo.toml --target x86_64-pc-windows-gnu

sdk:
	npm --prefix sdk/typescript ci
	npm --prefix sdk/typescript run generate
	npm --prefix sdk/typescript run build

blocks-wasm:
	cd sdk/rust/aphel-blocks && cargo build --release --target wasm32-unknown-unknown --features web
	cp sdk/rust/aphel-blocks/target/wasm32-unknown-unknown/release/aphel_blocks.wasm web/src/sdk/blocks/aphel_blocks.wasm
