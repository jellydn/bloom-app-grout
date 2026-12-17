# Build Grout for Bloom.
#
#   make build     cross-compile grout-cli for the handheld into the app
#   make test      go tests against a stubbed RomM, then the app.sh tests
#   make lint      go vet and shellcheck (POSIX sh: Bloom runs BusyBox ash)
#   make check     lint + test
#   make release   assemble dist/Grout.app.zip
#   make push      adb push the app onto a connected device
#   make clean     remove the binary and dist/

APP_NAME := Grout
APP_DIR := $(APP_NAME).app
# Every Bloom preview image so far is aarch64.
ARCH := arm64
CLI := $(APP_DIR)/bin/$(ARCH)/grout-cli
# The release job passes the tag; the app compares it with GitHub's releases.
VERSION ?= dev

PUSH_APPS_DIR ?= /mnt/SDCARD/_system/apps

.PHONY: all build test lint check release push clean

all: release

# Static, so it needs nothing from the firmware's libc.
build:
	mkdir -p $(dir $(CLI))
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) go build -trimpath -ldflags='-s -w -X main.version=$(VERSION)' -o $(CLI) ./cmd/grout-cli

test:
	go test ./...
	./test/run.sh

lint:
	go vet ./...
	shellcheck -s sh $(APP_DIR)/app.sh test/run.sh test/app.test.sh test/stubs/*

check: lint test

release: build
	rm -rf dist
	mkdir -p dist
	cp -R $(APP_DIR) dist/$(APP_DIR)
	chmod +x dist/$(APP_DIR)/app.sh dist/$(CLI)
	cd dist && zip -qr $(APP_NAME).app.zip $(APP_DIR)
	ls -lh dist

push: release
	adb push "dist/$(APP_DIR)/." "$(PUSH_APPS_DIR)/$(APP_DIR)"

clean:
	rm -rf dist $(APP_DIR)/bin
