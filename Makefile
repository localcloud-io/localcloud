BINARY_NAME := localcloud
DIST_DIR := dist
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
INSTALL_DIR ?= $(shell go env GOPATH)/bin
LDFLAGS := -ldflags "-s -w -X main.Version=$(VERSION)"
# Every module go.work joins; ./... stops at the root module.
MODULES := $(shell go list -m -f '{{.Dir}}')

.PHONY: all build install test fmt vet tidy clean check

all: build

build:
	@mkdir -p $(DIST_DIR)
	go build $(LDFLAGS) -o $(DIST_DIR)/$(BINARY_NAME) ./cmd/localcloud
	@for m in $(MODULES); do (cd $$m && go build -o /dev/null ./... && go vet ./...) || exit 1; done

install:
	GOBIN=$(INSTALL_DIR) go install $(LDFLAGS) ./cmd/localcloud
	ln -sf $(BINARY_NAME) $(INSTALL_DIR)/localaws

test:
	@for m in $(MODULES); do (cd $$m && go test -race ./...) || exit 1; done

fmt:
	go tool gofumpt -w .

vet:
	@for m in $(MODULES); do (cd $$m && go vet ./...) || exit 1; done

tidy:
	@for m in $(MODULES); do (cd $$m && go mod tidy) || exit 1; done

clean:
	rm -rf $(DIST_DIR) coverage.out

# What CI runs; push and read CI rather than running it locally.
check: vet test
