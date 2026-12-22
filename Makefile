.PHONY: test vet fmt check
test:
	go test ./...
vet:
	go vet ./...
fmt:
	gofmt -w ./cmd ./internal
check: fmt test vet
