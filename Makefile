# SPDX-License-Identifier: Apache-2.0 OR MIT
# Copyright (c) 2026 Sebastien Rousseau

VERSION ?= dev
# DEBUG=1 keeps the symbol table and DWARF data (no -s -w).
DEBUG ?= 0
ifeq ($(DEBUG),1)
STRIP_FLAGS :=
else
STRIP_FLAGS := -s -w
endif
LDFLAGS := $(STRIP_FLAGS) -X main.version=$(VERSION)
export CGO_ENABLED := 0

# Install locations follow the GNU conventions: PREFIX and DESTDIR.
PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
MANDIR ?= $(PREFIX)/share/man
DESTDIR ?=

.PHONY: all test lint build manpage bench budget soak mutate fmt-check vet install uninstall repro

all: lint test build

# What the tests of the part that ends processes would notice.
mutate:
	go run ./tools/mutate -min 80 ./internal/control ./internal/alert

test:
	CGO_ENABLED=1 go test -race ./...

lint: fmt-check vet
	golangci-lint run ./...

fmt-check:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

build:
	go build -trimpath -ldflags '$(LDFLAGS)' -o bin/dot-top ./cmd/dot-top

# The page of man, with the version that it is for.
manpage:
	@mkdir -p bin
	sed 's/@VERSION@/$(VERSION)/' man/dot-top.1 > bin/dot-top.1

install: build manpage
	install -d '$(DESTDIR)$(BINDIR)'
	install -m 0755 bin/dot-top '$(DESTDIR)$(BINDIR)/dot-top'
	install -d '$(DESTDIR)$(MANDIR)/man1'
	install -m 0644 bin/dot-top.1 '$(DESTDIR)$(MANDIR)/man1/dot-top.1'

uninstall:
	rm -f '$(DESTDIR)$(BINDIR)/dot-top' '$(DESTDIR)$(MANDIR)/man1/dot-top.1'

# Build twice from clean caches and require identical binaries.
repro:
	go build -trimpath -ldflags '$(LDFLAGS)' -o bin/repro-a ./cmd/dot-top
	go clean -cache
	go build -trimpath -ldflags '$(LDFLAGS)' -o bin/repro-b ./cmd/dot-top
	cmp bin/repro-a bin/repro-b
	@echo "reproducible: $$(shasum -a 256 bin/repro-a | cut -d' ' -f1)"

# The live view stays within 1% of a core and 20 MiB.
budget:
	DOT_TOP_BUDGET=1 go test -count=1 -run '^TestBudget$$' -v ./cmd/dot-top

# The live view and the recorder run for a day and do not grow.
SOAK ?= 24h
soak:
	DOT_TOP_SOAK=$(SOAK) go test -count=1 -timeout 0 -run '^TestSoak$$' -v ./cmd/dot-top

bench:
	go test -run '^$$' -bench . -benchmem ./...
