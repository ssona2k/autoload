# Static binaries with the playbook embedded. Copy one to a machine and run it.
BIN     := bootstrap
PKG     := ./cmd/bootstrap
LDFLAGS := -s -w
TARGETS := linux-amd64 linux-arm64 darwin-arm64 darwin-amd64

.PHONY: build dist test lint clean

build:
	go build -o $(BIN) $(PKG)

dist: $(addprefix dist/$(BIN)-,$(TARGETS))

dist/$(BIN)-%: $(shell find . -name '*.go' -o -path './ansible/*' -type f) go.mod
	CGO_ENABLED=0 GOOS=$(word 1,$(subst -, ,$*)) GOARCH=$(word 2,$(subst -, ,$*)) \
		go build -trimpath -ldflags '$(LDFLAGS)' -o $@ $(PKG)

test:
	go vet ./...
	go test ./...

lint:
	cd ansible && ansible-playbook site.yml --syntax-check && ansible-lint --profile production

clean:
	rm -rf $(BIN) dist
