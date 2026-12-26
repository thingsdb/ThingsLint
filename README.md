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

Save an interface snapshot (`.mp`) from a live ThingsDB instance:

```bash
tilint -host localhost:9200 -token "$THINGSDB_TOKEN" -save schema.mp
```

Lint local `.ti` files against a saved snapshot:

```bash
tilint -f schema.mp path/to/file.ti
```

Or lint directly against a live ThingsDB instance without saving a snapshot:

```bash
tilint -host localhost:9200 -token "$THINGSDB_TOKEN" -live
```

Pass initial variable types or override scope/timeout:

```bash
tilint -f schema.mp -scope //stuff -vars vars.json path/to/file.ti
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

```bash
go test ./...
go vet ./...
CGO_ENABLED=0 go build -trimpath -o tilint ./cmd/tilint
```

## Build for release

```bash
VERSION=0.1.0

for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
  GOOS=${target%/*}mkdir bin
  GOARCH=${target#*/}
  dir="bin/${GOOS}-${GOARCH}"
  mkdir -p "$dir"
  GOOS="$GOOS" GOARCH="$GOARCH" CGO_ENABLED=0 go build -trimpath -o "$dir/tilint" ./cmd/tilint
  tar -zcf "bin/tilint-${GOOS}-${GOARCH}-${VERSION}.tar.gz" -C "$dir" tilint
done

for arch in amd64 arm64; do
  dir="bin/windows-${arch}"
  mkdir -p "$dir"
  GOOS=windows GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -o "$dir/tilint.exe" ./cmd/tilint
  tar -zcf "bin/tilint-windows-${arch}-${VERSION}.tar.gz" -C "$dir" tilint.exe
done
```

## Update

```bash
go get -u ./...
go mod tidy
```