.PHONY: build test race lint api web

build:
	go build ./...
	npm --prefix web run build

test:
	go test ./... -count=1
	npm --prefix web test

race:
	go test -race ./...

lint:
	go vet ./...
	npm --prefix web run typecheck
	python scripts/check_markdown_links.py

api:
	go run ./cmd/platform-api

web:
	npm --prefix web run dev
