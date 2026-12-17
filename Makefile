# ==============================================================================
# Targets
# ==============================================================================

build:
	go build -o bin/server ./cmd/server
	go build -o bin/client ./cmd/client

run-server:
	go run ./cmd/server --config .env.example

test:
	go test -v ./...

vet:
	go vet ./...

clean:
	rm -rf bin/

re:
	clean build

.PHONY: build run-server test vet clean re