default: fmt lint install generate

build:
	go build -v ./...

install: build
	go install -v ./...

lint:
	go vet ./...
	test -z "$$(gofmt -l .)"

# Docs in docs/ come from the schema, templates/ and examples/.
generate:
	cd tools && go generate ./...

fmt:
	gofmt -s -w -e .
	terraform fmt -recursive examples

# Unit tests: the resource tests run the terraform binary on PATH (or TF_ACC_TERRAFORM_PATH) against an in-memory
# Kiri Cloud.
test:
	go test -v -cover -timeout=10m ./...

# Acceptance tests against a real Kiri Cloud: KIRI_TOKEN (and KIRI_ENDPOINT, KIRI_TEAM, KIRI_CA_FILE as needed).
testacc:
	TF_ACC=1 go test -v -cover -timeout 30m ./internal/provider/ -run TestAcc

.PHONY: fmt lint test testacc build install generate
