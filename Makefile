VERSION ?= 0.1.0
BINARY  := tilint
PKG     := ./cmd/tilint

UNIX_TARGETS    := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64
WINDOWS_ARCHS   := amd64 arm64

.PHONY: test vet build release clean

test:
	go test ./...

vet:
	go vet ./...

build:
	CGO_ENABLED=0 go build -trimpath -o $(BINARY) $(PKG)

release: clean
	@mkdir -p bin
	@set -e; \
	for target in $(UNIX_TARGETS); do \
		goos=$${target%/*}; \
		goarch=$${target#*/}; \
		dir="bin/$${goos}-$${goarch}"; \
		mkdir -p "$$dir"; \
		GOOS="$$goos" GOARCH="$$goarch" CGO_ENABLED=0 go build -trimpath -o "$$dir/$(BINARY)" $(PKG); \
		tar -zcf "bin/$(BINARY)-$${goos}-$${goarch}-$(VERSION).tar.gz" -C "$$dir" $(BINARY); \
	done; \
	for arch in $(WINDOWS_ARCHS); do \
		dir="bin/windows-$${arch}"; \
		mkdir -p "$$dir"; \
		GOOS=windows GOARCH="$$arch" CGO_ENABLED=0 go build -trimpath -o "$$dir/$(BINARY).exe" $(PKG); \
		tar -zcf "bin/$(BINARY)-windows-$${arch}-$(VERSION).tar.gz" -C "$$dir" $(BINARY).exe; \
	done

clean:
	rm -rf bin $(BINARY) $(BINARY).exe