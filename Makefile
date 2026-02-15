.PHONY: build install docker-build docker-run dev test clean poc-hugot poc-lancedb

VERSION    := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
IMAGE      := govec:$(VERSION)
INSTALL_DIR := $(HOME)/.local

# ── Docker build (recommended) ────────────────────────────────
build:
	docker build --platform linux/amd64 --target artifacts --output type=local,dest=dist/ .
	@echo ""
	@echo "Built: dist/govec + dist/lib/libonnxruntime.so"
	@echo "Run:   LD_LIBRARY_PATH=dist/lib dist/govec --help"

install: build
	mkdir -p $(INSTALL_DIR)/bin $(INSTALL_DIR)/lib
	cp dist/govec $(INSTALL_DIR)/bin/
	cp dist/lib/libonnxruntime.so $(INSTALL_DIR)/lib/
	@echo ""
	@echo "Installed to $(INSTALL_DIR)/bin/govec"
	@echo "Ensure LD_LIBRARY_PATH includes $(INSTALL_DIR)/lib"

docker-build:
	docker build --platform linux/amd64 --target runtime -t $(IMAGE) .

docker-run:
	docker run --rm -it \
		-v $(HOME)/code:/data:ro \
		-v $(HOME)/.cache/govec:/root/.cache/govec \
		-v $(HOME)/.config/govec:/root/.config/govec:ro \
		$(IMAGE) $(ARGS)

# ── Local dev (requires native deps installed) ────────────────
dev:
	CGO_ENABLED=1 go build -tags ORT -o govec .

test:
	go test -v ./internal/extract/... ./internal/enrich/... ./internal/pipeline/... ./internal/rerank/...

test-all:
	CGO_ENABLED=1 go test -tags ORT -v ./...

poc-hugot:
	CGO_ENABLED=1 go test -tags ORT -v -run TestHugot ./internal/embed/...

poc-lancedb:
	CGO_ENABLED=1 go test -tags ORT -v -run TestLanceDB ./internal/store/...

clean:
	rm -rf dist/ govec
