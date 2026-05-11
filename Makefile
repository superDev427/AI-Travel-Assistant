.PHONY: run test build tidy clean

run:
	go run ./cmd/server

build:
	go build -o bin/server ./cmd/server

test:
	go test ./...

tidy:
	go mod tidy

clean:
	rm -rf bin data
