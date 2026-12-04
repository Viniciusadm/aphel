SHELL := /usr/bin/env bash

CARGO := cd back && cargo
NPM := npm --prefix web

.DEFAULT_GOAL := help

.PHONY: help up down modules dev-back dev-web lint fmt api-types build deploy-image
.PHONY: sdk catalog-docs probe blocks-wasm build-windows connector connector-windows

help:
	@echo "Targets:"
	@echo "  up         start MySQL and Mailpit (docker compose)"
	@echo "  down       stop the development environment"
	@echo "  modules    generate the module registries from back/aphel.modules.toml"
	@echo "  dev-back   run the backend at http://127.0.0.1:3001"
	@echo "  dev-web    run Vite with /api proxied to the backend"
	@echo "  lint       arch check, cargo fmt --check, clippy -D warnings, oxlint, typecheck"
	@echo "  fmt        cargo fmt"
	@echo "  probe      run the phase-gate invariant probe (no database, failures only)"
	@echo "  catalog-docs  regenerate docs/modules/hooks.md, docs/plugins/host-catalog.md and the SDK catalog files"
	@echo "  api-types  generate web/src/api/schema.d.ts from the OpenAPI document"
	@echo "  build      release build (web + binary)"
	@echo "  deploy-image  quick Docker image from a local deploy-profile build (DEPLOY_TAG=aphel:<tag>)"
	@echo "  build-windows  release build for Windows (x86_64-pc-windows-gnu, needs mingw-w64)"
	@echo "  connector  release build of the local connector agent (connector/)"
	@echo "  connector-windows  the local connector agent for Windows (needs mingw-w64)"
	@echo "  sdk        generate types and build the TypeScript SDK (sdk/typescript)"
	@echo "  blocks-wasm  build the content blocks validator for the browser (web/src/sdk/blocks/aphel_blocks.wasm)"

up:
	docker compose up -d --wait

down:
	docker compose down

modules:
	$(CARGO) run -q -p xtask -- modules sync
	$(CARGO) run -q -p xtask -- themes sync

web/node_modules: web/package-lock.json
	$(NPM) ci
	@touch $@

web/dist: | web/node_modules
	$(NPM) run build

dev-back: modules | web/dist
	cd back && cargo run -- serve

dev-web: modules | web/node_modules
	$(NPM) run dev


lint: | web/dist
	$(CARGO) run -q -p xtask -- modules sync --check
	$(CARGO) run -q -p xtask -- themes sync --check
	$(CARGO) run -q -p xtask -- arch check
	$(CARGO) fmt --all --check
	$(CARGO) clippy --workspace --all-targets -- -D warnings
	$(NPM) run lint
	$(NPM) run typecheck

fmt:
	$(CARGO) fmt --all

probe:
	@$(CARGO) run -q -p aphel -- probe

catalog-docs:
	$(CARGO) run -q -p aphel -- catalog --markdown hooks > ../docs/modules/hooks.md
	$(CARGO) run -q -p aphel -- catalog --markdown host > ../docs/plugins/host-catalog.md
	$(CARGO) run -q -p aphel -- catalog --sdk rust > ../sdk/rust/aphel-plugin-sdk/src/catalog.rs
	$(CARGO) run -q -p aphel -- catalog --sdk js > ../sdk/js/aphel-plugin-sdk/src/catalog.js
	$(CARGO) run -q -p aphel -- catalog --sdk js-types > ../sdk/js/aphel-plugin-sdk/src/catalog.d.ts

api-types: | web/node_modules
	$(NPM) run api:types

build: modules
	./build.sh

DEPLOY_TAG ?= aphel:$(shell git rev-parse --short=8 HEAD)

deploy-image: modules | web/node_modules
	$(NPM) run build
	cd back && SQLX_OFFLINE=true cargo build --profile deploy -p aphel --bin aphel
	mkdir -p back/target/deploy-image
	cp back/target/deploy/aphel back/target/deploy-image/aphel
	docker build -f docker/Dockerfile.deploy -t $(DEPLOY_TAG) back/target/deploy-image

build-windows: modules
	APHEL_TARGET=x86_64-pc-windows-gnu ./build.sh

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
