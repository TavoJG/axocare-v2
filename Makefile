.PHONY: test check api build scripts

test:
	go test -race ./...

api:
	python3 scripts/validate-api.py

scripts:
	python3 -m unittest discover -s scripts -p "test_*.py"
	node --test scripts/dashboard.test.cjs

check: api scripts
	go vet ./...
	go test -race ./...
	pre-commit run --all-files

build:
	mkdir -p dist
	go build -mod=readonly -trimpath -o dist/axocare-pi ./cmd/axocare-pi
	go build -mod=readonly -trimpath -o dist/axocare-camera ./cmd/axocare-camera
