[![CI (golang)](https://github.com/thingsdb/ThingsLint/actions/workflows/ci.yaml/badge.svg)](https://github.com/thingsdb/ThingsLint/actions/workflows/ci.yaml)
[![Release Version](https://img.shields.io/github/release/thingsdb/ThingsLint)](https://github.com/thingsdb/ThingsLint/releases)

# ThingsLint

**tilint** is the static analyzer and linter for [ThingsDB](https://docs.thingsdb.io) code, procedures, and type/enum methods.

## Installation

**1. Download the latest version:**

- [Linux (amd64)](https://github.com/thingsdb/ThingsLint/releases/download/v0.1.0/tilint-linux-amd64-0.1.0.tar.gz)
- [Linux (arm64)](https://github.com/thingsdb/ThingsLint/releases/download/v0.1.0/tilint-linux-arm64-0.1.0.tar.gz)
- [Darwin (amd64)](https://github.com/thingsdb/ThingsLint/releases/download/v0.1.0/tilint-darwin-amd64-0.1.0.tar.gz)
- [Darwin (arm64)](https://github.com/thingsdb/ThingsLint/releases/download/v0.1.0/tilint-darwin-arm64-0.1.0.tar.gz)
- [Windows (amd64)](https://github.com/thingsdb/ThingsLint/releases/download/v0.1.0/tilint-windows-amd64-0.1.0.tar.gz)
- [Windows (arm64)](https://github.com/thingsdb/ThingsLint/releases/download/v0.1.0/tilint-windows-arm64-0.1.0.tar.gz)

**2. Extract the contents of the archive using a tool like `tar`. Here's an example for Linux (amd64):**

```bash
tar -xzvf tilint-linux-amd64-0.1.0.tar.gz
```

**3. Install:**

Move `tilint` (or `tilint.exe` on Windows) onto your `PATH`:

```bash
sudo install -m 0755 tilint /usr/local/bin/tilint
```

## Usage

Lint against one or more `.mp` interface snapshot files:

```bash
tilint -f schema.mp
```

Lint against a live ThingsDB instance (and optionally save the snapshot):

```bash
tilint -host localhost:9200 -token "$THINGSDB_TOKEN" -live -save schema.mp
```

With initial variable types and a custom scope:

```bash
tilint -f schema.mp -scope //stuff -vars vars.json -timeout 15s
```

### Flags

```text
  -f value
        path to interface .mp snapshot file (repeatable)
  -host string
        ThingsDB host (e.g. localhost:9200) for live query
  -live
        also lint procedures, type methods, and enum methods from ThingsDB
  -password string
        ThingsDB password (when not using -token)
  -save string
        write loaded/fetched interfaces to a .mp file
  -scope string
        ThingsDB scope (default "//stuff")
  -timeout duration
        ThingsDB query timeout (default 10s)
  -token string
        ThingsDB auth token
  -user string
        ThingsDB username (when not using -token) (default "admin")
  -vars string
        path to JSON file with initial variable types
```

## Local development / custom build

**1. Run tests and checks:**

```bash
go test ./...
go vet ./...
```

**2. Build the binary:**

```bash
CGO_ENABLED=0 go build -trimpath -o tilint ./cmd/tilint
```

## Build for release

```bash
VERSION=0.1.0

mkdir -p bin/darwin-amd64
GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o bin/darwin-amd64/tilint ./cmd/tilint
tar -zcf "bin/tilint-darwin-amd64-${VERSION}.tar.gz" -C ./bin/darwin-amd64/ tilint

mkdir -p bin/darwin-arm64
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o bin/darwin-arm64/tilint ./cmd/tilint
tar -zcf "bin/tilint-darwin-arm64-${VERSION}.tar.gz" -C ./bin/darwin-arm64/ tilint

mkdir -p bin/linux-amd64
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o bin/linux-amd64/tilint ./cmd/tilint
tar -zcf "bin/tilint-linux-amd64-${VERSION}.tar.gz" -C ./bin/linux-amd64/ tilint

mkdir -p bin/linux-arm64
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o bin/linux-arm64/tilint ./cmd/tilint
tar -zcf "bin/tilint-linux-arm64-${VERSION}.tar.gz" -C ./bin/linux-arm64/ tilint

mkdir -p bin/windows-amd64
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o bin/windows-amd64/tilint.exe ./cmd/tilint
tar -zcf "bin/tilint-windows-amd64-${VERSION}.tar.gz" -C ./bin/windows-amd64/ tilint.exe

mkdir -p bin/windows-arm64
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o bin/windows-arm64/tilint.exe ./cmd/tilint
tar -zcf "bin/tilint-windows-arm64-${VERSION}.tar.gz" -C ./bin/windows-arm64/ tilint.exe
```

## Update

Go packages:

```bash
go get -u ./...
go mod tidy
```