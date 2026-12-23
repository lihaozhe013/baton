.PHONY: build web web-deps test typecheck clean

BINARY := bin/baton

build: web
	@mkdir -p bin
	go build -o $(BINARY) ./cmd/baton

web: web-deps
	cd web && bun run build

web-deps:
	cd web && bun install --frozen-lockfile

test:
	go test ./...

typecheck:
	cd web && bun run typecheck

clean:
	rm -rf bin
