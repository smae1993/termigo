.PHONY: help frontend build run test test-race vet fmt check clean

APP_NAME := termigo
UNAME_S := $(shell uname -s 2>/dev/null || echo Unknown)
GO_TAGS := production
EXTRA_TAGS :=

ifeq ($(UNAME_S),Linux)
  HAS_GTK4 := $(shell pkg-config --exists gtk4 webkitgtk-6.0 2>/dev/null && echo yes || echo no)
  ifneq ($(HAS_GTK4),yes)
    EXTRA_TAGS := gtk3
    GO_TAGS := production,gtk3
  endif
endif

help:
	@echo "Termigo developer targets:"
	@echo "  make run        Build frontend + desktop app and launch it"
	@echo "  make build      Build frontend + production desktop binary (./$(APP_NAME))"
	@echo "  make frontend   Install deps (if needed) and build frontend"
	@echo "  make test       Run Go unit tests"
	@echo "  make test-race  Run Go unit tests with -race"
	@echo "  make vet        Run go vet"
	@echo "  make fmt        Format Go source files"
	@echo "  make check      Run fmt check, frontend build, test-race, and vet"
	@echo "  make clean      Remove built binary"

frontend:
	@if [ ! -d frontend/node_modules ]; then npm --prefix frontend ci; fi
	npm --prefix frontend run build
	@touch frontend/dist/.gitkeep

build: frontend
	go build -tags "$(GO_TAGS)" -o $(APP_NAME) .

run: build
	./$(APP_NAME)

test:
	go test -v ./internal/...

test-race:
	go test -race -v ./internal/...

vet:
	@if [ -n "$(EXTRA_TAGS)" ]; then go vet -tags "$(EXTRA_TAGS)" ./...; else go vet ./...; fi

fmt:
	gofmt -w .

check: frontend test-race vet
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files:"; echo "$$unformatted"; exit 1; \
	fi

clean:
	rm -f $(APP_NAME) $(APP_NAME).exe
