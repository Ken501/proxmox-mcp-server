PVE_VERSION ?= 9.3.1
LOCALBIN ?= $(CURDIR)/bin
CHART := charts/proxmox-mcp-server
CHART_VALUES := --set proxmox.url=https://pve.example.com:8006 --set proxmox.existingSecret=proxmox --set auth.existingSecret=access

.PHONY: help
help: ## Show this help.
	@awk 'BEGIN {FS = ":.*##"} /^[a-z-]+:.*##/ {printf "  %-14s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: build
build: ## Build the server into ./bin.
	go build -o $(LOCALBIN)/proxmox-mcp-server .

.PHONY: test
test: ## Run the tests.
	go test ./...

.PHONY: lint
lint: ## Lint the code.
	go tool -modfile=tools/go.mod golangci-lint run

.PHONY: test-e2e
test-e2e: ## Run the documented setups against a real Proxmox VE in a throwaway container.
	test/e2e/run.sh

.PHONY: test-chart
test-chart: ## Install the chart in a throwaway kind cluster and test it.
	hack/test-chart.sh

.PHONY: update-api
update-api: ## Download Proxmox's current API definition; set PVE_VERSION to the version it describes.
	go run ./hack/genapi -version $(PVE_VERSION)

.PHONY: docs
docs: ## Write docs/reference/api-calls.md from the API definition in the repo.
	go run ./hack/genapi -docs

.PHONY: verify
verify: docs ## Fail when the generated docs differ from what is committed.
	git diff --exit-code -- docs/reference/api-calls.md

.PHONY: helm-lint
helm-lint: ## Lint and render the Helm chart.
	helm lint $(CHART) --strict $(CHART_VALUES)
	helm template test $(CHART) $(CHART_VALUES) > /dev/null
	helm template test $(CHART) $(CHART_VALUES) --set ingress.enabled=true --set ingress.host=mcp.example.com --set proxmox.caConfigMap=ca > /dev/null
