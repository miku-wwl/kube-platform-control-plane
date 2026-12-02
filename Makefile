.PHONY: build test race lint api web

build:
	go build ./...
	pnpm --dir web build

test:
	go test ./... -count=1
	pnpm --dir web test

race:
	go test -race ./...

lint:
	go vet ./...
	pnpm --dir web typecheck
	pnpm --dir web lint
	python scripts/check_markdown_links.py

api:
	go run ./cmd/platform-api

web:
	pnpm --dir web dev
