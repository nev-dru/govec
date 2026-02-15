# ──────────────────────────────────────────────────────────────
# Stage 1: Build with native dependencies
# Ubuntu 24.04 needed: lancedb-go prebuilt .a requires glibc ≥ 2.38
# ──────────────────────────────────────────────────────────────
FROM ubuntu:24.04 AS builder

ARG GO_VERSION=1.24.2
ARG ONNXRUNTIME_VERSION=1.23.2
ARG HUGOT_VERSION=0.5.3
ARG LANCEDB_VERSION=v0.1.2

# System deps for CGO + Go installation
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential \
    ca-certificates \
    curl \
    git \
    && rm -rf /var/lib/apt/lists/*

# Install Go from official tarball
RUN curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz" \
    | tar xz -C /usr/local
ENV PATH="/usr/local/go/bin:/root/go/bin:${PATH}"
ENV GOPATH="/root/go"

# Hugot dep: prebuilt libtokenizers.a (Rust-based HF tokenizer)
RUN curl -fsSL \
    "https://github.com/knights-analytics/hugot/releases/download/v${HUGOT_VERSION}/libtokenizers.a" \
    -o /usr/lib/libtokenizers.a

# ONNX Runtime: shared library for hugot ORT backend
RUN curl -fsSL \
    "https://github.com/microsoft/onnxruntime/releases/download/v${ONNXRUNTIME_VERSION}/onnxruntime-linux-x64-${ONNXRUNTIME_VERSION}.tgz" \
    | tar xz --strip-components=1 -C /tmp/ && \
    cp /tmp/lib/libonnxruntime.so.${ONNXRUNTIME_VERSION} /usr/lib/libonnxruntime.so && \
    ldconfig

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

# LanceDB: download prebuilt native Rust library into the module cache
RUN LANCEDB_MOD=$(go env GOPATH)/pkg/mod/github.com/lancedb/lancedb-go@${LANCEDB_VERSION} && \
    chmod -R u+w ${LANCEDB_MOD} && \
    cd ${LANCEDB_MOD} && \
    bash scripts/download-artifacts.sh ${LANCEDB_VERSION}

COPY . .

# Build with all CGO dependencies.
# --allow-multiple-definition: both libtokenizers.a and liblancedb_go.a are Rust
# static libs that each include the Rust stdlib (rust_eh_personality etc.)
RUN LANCEDB_MOD=$(go env GOPATH)/pkg/mod/github.com/lancedb/lancedb-go@${LANCEDB_VERSION} && \
    CGO_ENABLED=1 \
    CGO_LDFLAGS="${LANCEDB_MOD}/lib/linux_amd64/liblancedb_go.a -lm -ldl -lpthread -Wl,--allow-multiple-definition" \
    go build -tags ORT -ldflags="-s -w" -o /out/govec .

# ──────────────────────────────────────────────────────────────
# Stage 2: Minimal runtime image
# ──────────────────────────────────────────────────────────────
FROM ubuntu:24.04 AS runtime

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /usr/lib/libonnxruntime.so /usr/lib/libonnxruntime.so
RUN ln -s /usr/lib/libonnxruntime.so /usr/lib/onnxruntime.so && ldconfig

COPY --from=builder /out/govec /usr/local/bin/govec

RUN mkdir -p /root/.cache/govec
VOLUME ["/data", "/root/.cache/govec"]

ENTRYPOINT ["govec"]

# ──────────────────────────────────────────────────────────────
# Stage 3: Extract artifacts for local use
# ──────────────────────────────────────────────────────────────
FROM scratch AS artifacts
COPY --from=builder /out/govec /govec
COPY --from=builder /usr/lib/libonnxruntime.so /lib/libonnxruntime.so
