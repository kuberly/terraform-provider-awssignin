# Build and publish the provider into a filesystem mirror.
#
# A filesystem mirror is how the Kuberly terragrunt runner will consume this
# until the provider is published to a registry: `dev_overrides` cannot be used
# for apply, and it fights the dependency lock file even for plan (measured
# 2026-09-08 - OpenTofu asks for `tofu init`, which then cannot find the provider
# in any registry). A mirror is the mechanism that works for both.

VERSION ?= 1.0.0
BINARY  := terraform-provider-awssignin
OS_ARCH ?= $(shell go env GOOS)_$(shell go env GOARCH)

# Default mirror location. Point MIRROR at the runner image's provider mirror to
# publish there instead.
MIRROR ?= $(HOME)/.terraform.d/plugins
NAMESPACE := registry.opentofu.org/kuberly/awssignin

.PHONY: build test vet fmt install clean

build:
	go build -ldflags "-X main.version=$(VERSION)" -o dist/$(BINARY) .

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

# Lay the binary out in the unpacked layout a filesystem mirror expects:
#   <mirror>/<host>/<namespace>/<type>/<version>/<os>_<arch>/<binary>
install: build
	mkdir -p $(MIRROR)/$(NAMESPACE)/$(VERSION)/$(OS_ARCH)
	cp dist/$(BINARY) $(MIRROR)/$(NAMESPACE)/$(VERSION)/$(OS_ARCH)/$(BINARY)
	@echo "installed to $(MIRROR)/$(NAMESPACE)/$(VERSION)/$(OS_ARCH)"
	@echo "point OpenTofu at it with a provider_installation { filesystem_mirror { path = \"$(MIRROR)\" } } block"

clean:
	rm -rf dist
