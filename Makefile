BINARY := linkedin-mcp
PKG    := ./cmd/linkedin-mcp

.PHONY: build run test vet lint fmt check clean

# Build the binary into ./bin
build:
	go build -o bin/$(BINARY) $(PKG)

# Run a subcommand without building: make run ARGS=whoami
run:
	go run $(PKG) $(ARGS)

test:
	go test ./...

vet:
	go vet ./...

# staticcheck, fetched on demand (nothing installed globally)
lint:
	go run honnef.co/go/tools/cmd/staticcheck@latest ./...

fmt:
	gofmt -w .

# Everything worth running before a push
check: vet test lint

clean:
	rm -rf bin dist
