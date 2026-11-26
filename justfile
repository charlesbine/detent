default:
    @just --list

# Run the frontend against demo data
ui:
    npm run dev

# Build the embedded frontend and Go binary
build:
    npm run check
    npm run build
    mkdir -p bin
    go build -o bin/detent ./cmd/detent

# Run the complete hub using the explicit demo configuration
demo: build
    ./bin/detent serve --config examples/detent.demo.yaml --data /tmp/detent-demo.sqlite

# Run all checks
test:
    npm run check
    npm run build
    go test ./...

# Format the Go control plane
fmt:
    go fmt ./...
