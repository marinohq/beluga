GOLANGCI_VERSION := v2.15.0
PKG := ./...
# COVER=dir writes a coverprofile there (go-unit.cov): a report, never a gate.
cover = $(if $(COVER),-coverprofile=$(abspath $(COVER))/$(1).cov -covermode=atomic)
# JUNIT=dir also writes JUnit XML there (CI uploads it and shows a summary). Same tests, same flags, same exit code.
GOTESTSUM := go run gotest.tools/gotestsum@v1.13.0
gotest = $(if $(JUNIT),mkdir -p $(abspath $(JUNIT)) && $(GOTESTSUM) --format pkgname-and-test-fails --junitfile $(abspath $(JUNIT))/$(1).xml --,go test)

# A belugad that a test starts never touches the developer's keyring.
export BELUGA_KEYRING := off

.PHONY: build test vet lint vulncheck fmt tailcat integration clean
build:            ## build belugad + beluga into ./bin
	go build -o bin/ ./cmd/...
test:             ## unit tests with the race detector (mandatory)
	$(if $(COVER),mkdir -p $(abspath $(COVER)))
	$(call gotest,go-unit) -race -count=1 $(call cover,go-unit) $(PKG)
vet:
	go vet $(PKG)
lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) run
vulncheck:        ## known vulnerabilities in code we call (needs jq and network)
	./vulncheck.sh
fmt:
	gofmt -s -w .
tailcat:          ## build the tailcat benchmark baseline (eval only; its own module, Go >= 1.27.1)
	cd internal/bench/tailcat && go build -tags tailcat -o ../../../bin/tcbench .
integration:
	$(call gotest,go-integration) -race -tags integration ./test/integration/...
clean:
	rm -rf bin/
