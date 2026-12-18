# EdenX Makefile
BINARY   = eden
MODULE   = edenx.dev/eden
VERSION  = 0.7.1
PREFIX  ?= /usr/local
LDFLAGS  = -ldflags "-X main.Version=$(VERSION) -s -w"

.PHONY: all build install uninstall deb release clean

all: build

## build: Build binary for the current platform
build:
	go build $(LDFLAGS) -o $(BINARY) .

## install: Install eden to $(PREFIX)/bin (works with GNU and BSD/macOS install)
install: build
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 755 $(BINARY) $(DESTDIR)$(PREFIX)/bin/$(BINARY)
	@echo "Installed: $(DESTDIR)$(PREFIX)/bin/$(BINARY)"

## uninstall: Remove eden from $(PREFIX)/bin
uninstall:
	rm -f $(DESTDIR)$(PREFIX)/bin/$(BINARY)
	@echo "Uninstalled"

## deb: Build a .deb package (requires dpkg-deb)
deb: build
	mkdir -p .debpkg/usr/local/bin
	mkdir -p .debpkg/DEBIAN
	cp $(BINARY) .debpkg/usr/local/bin/
	cp debian/control .debpkg/DEBIAN/control
	sed -i.bak "s/^Version:.*/Version: $(VERSION)/" .debpkg/DEBIAN/control && rm .debpkg/DEBIAN/control.bak
	dpkg-deb --build .debpkg $(BINARY)_$(VERSION)_amd64.deb
	rm -rf .debpkg
	@echo "Built: $(BINARY)_$(VERSION)_amd64.deb"

## release: Build binaries for all supported platforms into dist/
release:
	mkdir -p dist
	GOOS=linux  GOARCH=amd64  go build $(LDFLAGS) -o dist/$(BINARY)-linux-amd64  .
	GOOS=linux  GOARCH=386    go build $(LDFLAGS) -o dist/$(BINARY)-linux-386     .
	GOOS=linux  GOARCH=arm64  go build $(LDFLAGS) -o dist/$(BINARY)-linux-arm64  .
	GOOS=darwin GOARCH=arm64  go build $(LDFLAGS) -o dist/$(BINARY)-darwin-arm64 .
	GOOS=darwin GOARCH=amd64  go build $(LDFLAGS) -o dist/$(BINARY)-darwin-amd64 .
	@echo "Release binaries in dist/"

## clean: Remove build artifacts
clean:
	rm -f $(BINARY)
	rm -rf dist/ .debpkg/
	rm -f *.deb

## help: Show this help
help:
	@grep -E '^## ' Makefile | sed 's/## /  /'
