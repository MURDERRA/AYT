BINARY   := ayt
BUILD    := ./build
INSTALL  := $(HOME)/.local/bin

.PHONY: all deps build install run clean

all: build

# Run after cloning — downloads dependencies and generates go.sum
deps:
	go mod download
	go mod tidy

build:
	mkdir -p $(BUILD)
	go build -ldflags="-s -w" -o $(BUILD)/$(BINARY) ./

# Устанавливает в ~/.local/bin (есть в PATH на Arch+illogical-impulse)
install: build
	install -Dm755 $(BUILD)/$(BINARY) $(INSTALL)/$(BINARY)
	@echo "Installed: $(INSTALL)/$(BINARY)"

run: build
	$(BUILD)/$(BINARY)

clean:
	rm -rf $(BUILD)
