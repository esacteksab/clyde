MAKEFLAGS += --warn-undefined-variables
SHELL := bash
GO_VERSION ?=
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := all
.DELETE_ON_ERROR:
.SUFFIXES:

.PHONY: audit
audit: tidy fmt
		go vet ./...
		@for pkg in $$(go list ./...); do \
				echo "staticcheck $$pkg"; \
				go tool -modfile=go.tool.mod staticcheck "$$pkg" || exit $$?; \
		done
		go tool -modfile=go.tool.mod govulncheck ./...
		golangci-lint run -v



.PHONY: clean
clean:
ifneq (,$(wildcard ./*plan.md))
	rm *plan.md
endif

ifneq (,$(wildcard ./*plan.out))
	rm *plan.out
endif

.PHONY: fmt
fmt:
	golines --base-formatter=gofumpt -w .
	go tool -modfile=go.tool.mod gofumpt -l -w -extra .


.PHONY: install

.PHONY: lint
lint:
	golangci-lint run -v

.PHONY: modernize
modernize:
	go run golang.org/x/tools/go/analysis/passes/modernize/cmd/modernize@latest -fix -test ./...

.PHONY: tidy
tidy:
		go mod tidy
		go mod tidy -modfile=go.tool.mod

.PHONY: update-tools
update-tools:
		go get -u -modfile=go.tool.mod honnef.co/go/tools/cmd/staticcheck
		go get -u -modfile=go.tool.mod golang.org/x/vuln/cmd/govulncheck
		go get -u -modfile=go.tool.mod github.com/segmentio/golines
		go get -u -modfile=go.tool.mod mvdan.cc/gofumpt
		go mod tidy -modfile=go.tool.mod

.PHONY: update
update: update-tools
		go get -u ./...
		go mod tidy

.PHONY: update-go-version
update-go-version:
	@if [ -z "$(or $(GO_VERSION),$(version))" ]; then \
		echo "Usage: make update-go-version GO_VERSION=1.25.11"; \
		echo "   or: make update-go-version version=1.25.11"; \
		exit 1; \
	fi
	./scripts/update-go-version.sh "$(or $(GO_VERSION),$(version))"
