BINARY   := ytc
BUILD    := ./build
INSTALL  := $(HOME)/.local/bin
VERSION  := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS  := -ldflags="-s -w -X main.version=$(VERSION)"

.PHONY: all deps build install run clean

all: build

deps:
	go mod download
	go mod tidy

build:
	mkdir -p $(BUILD)
	go build $(LDFLAGS) -o $(BUILD)/$(BINARY) ./

install: build
	install -Dm755 $(BUILD)/$(BINARY) $(INSTALL)/$(BINARY)
	@echo "Installed: $(INSTALL)/$(BINARY)"

run: build
	$(BUILD)/$(BINARY)

clean:
	rm -rf $(BUILD)
