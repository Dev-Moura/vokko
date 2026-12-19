GO ?= go

.PHONY: server-fmt server-test server-run server-migrate

server-fmt:
	cd server && $(GO) fmt ./...

server-test:
	cd server && $(GO) vet ./... && $(GO) test ./...

server-run:
	cd server && $(GO) run ./cmd/server


server-migrate:
	cd server && $(GO) run ./cmd/migrate
