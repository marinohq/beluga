GOLANGCI_VERSION := v2.15.0
PKG := ./...

.PHONY: build test vet lint fmt tailcat integration clean
build:            ## build belugad + beluga into ./bin
	go build -o bin/ ./cmd/...
test:             ## unit tests with the race detector (mandatory)
	go test -race -count=1 $(PKG)
vet:
	go vet $(PKG)
lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) run
fmt:
	gofmt -s -w .
tailcat:          ## build the tailcat benchmark baseline (eval only; its own module, Go >= 1.27.1)
	cd internal/bench/tailcat && go build -tags tailcat -o ../../../bin/tcbench .
integration:
	go test -race -tags integration ./test/integration/...
clean:
	rm -rf bin/
