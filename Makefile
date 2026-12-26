.PHONY: build test fmt vet

build:
	go build -o bin/translattey ./cmd/translattey

test:
	go test ./...

fmt:
	gofmt -w .

vet:
	go vet ./...