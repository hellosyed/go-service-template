.DEFAULT_GOAL := help
.PHONY: help run build test lint fmt vuln image chart kind rename test-rename

NAME := go-service-template
CHART := charts/$(NAME)
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

help: ## List the targets
	@awk -F ':.*## ' '/^[a-z-]+:.*## / { printf "%-12s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

run: ## Run the service on port 8080
	DRAIN_DELAY=0s go run ./cmd/$(NAME)

build: ## Build bin/go-service-template
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/$(NAME) ./cmd/$(NAME)

test: ## Run the tests with the race detector
	go test -race ./...

lint: ## Check formatting and lint
	golangci-lint fmt --diff
	golangci-lint run
	go mod tidy -diff

fmt: ## Format the code
	golangci-lint fmt

vuln: ## Look for known vulnerabilities in the code, its modules and Go itself
	go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

image: ## Build the image for this machine (needs BuildKit)
	docker build --build-arg VERSION=$(VERSION) --tag $(NAME):dev .

chart: ## Lint the Helm chart and check what it renders and refuses (needs helm and kubeconform)
	test/chart.sh

kind: image ## Install the image and the chart on a throwaway kind cluster, and restart it under load
	test/kind.sh

# template:start
rename: ## Turn this copy into your service: make rename MODULE=github.com/you/orders
	@scripts/rename.sh "$(MODULE)" "$(IMAGE)"

test-rename: ## Rename a copy in a temporary folder, then build, lint and test it
	test/rename.sh
# template:end
