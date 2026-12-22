watch:
	@air -c config/.air.toml

build: templ css
	@echo "Building the binary..."
	@go build -o ./tmp/main ./cmd/odinls

templ:
	@echo "Generating the templates..."
	@go tool templ generate



start: build
	@echo "Starting the service..."
	@./tmp/main

css-dev:
	@pnpm css:dev

css:
	@pnpm css

test:
	@go test -v ./...
	

test-cov:
	@go test -v -coverprofile=coverage.txt ./...

mocks:
	@mockery
