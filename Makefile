.PHONY: test check api build

test:
	go test -race ./...

api:
	python3 scripts/validate-api.py

check: api
	go vet ./...
	go test -race ./...
	pre-commit run --all-files

build:
	mkdir -p dist
	go build -mod=readonly -trimpath -o dist/axocare-pi ./cmd/axocare-pi
