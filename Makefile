.PHONY: build run linux package release licenses test check clean

ARCH ?= amd64
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
FLAGS = -trimpath -ldflags="-s -w -X main.version=$(VERSION)"

build: ## Build for this machine
	go generate ./web
	go build $(FLAGS) -o shakerauth .

run: build ## Build and start on http://localhost:8080
	./shakerauth

linux: ## Build dist/shakerauth for a server (ARCH=arm64 for ARM)
	go generate ./web
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) go build $(FLAGS) -o dist/shakerauth .

package: linux ## Also pack it with the install script, as dist/shakerauth.tgz
	COPYFILE_DISABLE=1 tar --no-xattrs -czf dist/shakerauth.tgz -C dist shakerauth -C .. LICENSE deploy

release: ## Everything a GitHub release needs, in dist
	rm -f dist/shakerauth-linux-* dist/SHA256SUMS dist/version.txt
	$(MAKE) package ARCH=amd64 && mv dist/shakerauth.tgz dist/shakerauth-linux-amd64.tgz
	$(MAKE) package ARCH=arm64 && mv dist/shakerauth.tgz dist/shakerauth-linux-arm64.tgz
	cd dist && shasum -a 256 shakerauth-linux-*.tgz > SHA256SUMS && echo $(VERSION) > version.txt

licenses: ## Collect the licenses of the Go libraries in the program. Run it after changing them.
	sh web/licenses.sh > web/static/licenses/go.txt

test: ## Run the server tests
	go generate ./web
	go vet ./...
	go test ./...

check: test ## Also check types and formatting (needs Node)
	cd web && npm ci --silent && npm run check

clean:
	rm -rf shakerauth dist web/static/app.js web/static/app.css web/static/theme.js web/node_modules
