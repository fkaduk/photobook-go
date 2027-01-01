FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY ui ./ui
RUN CGO_ENABLED=1 go build -trimpath -o /out/photobook-go ./cmd/web

FROM debian:bookworm-slim AS typst
ARG TARGETARCH
ARG TYPST_VERSION=0.13.1
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl xz-utils \
    && rm -rf /var/lib/apt/lists/*
RUN case "$TARGETARCH" in \
        amd64) typst_arch=x86_64 ;; \
        arm64) typst_arch=aarch64 ;; \
        *) echo "Unsupported Typst architecture: $TARGETARCH" >&2; exit 1 ;; \
    esac \
    && archive="typst-${typst_arch}-unknown-linux-musl" \
    && curl --fail --silent --show-error --location \
        "https://github.com/typst/typst/releases/download/v${TYPST_VERSION}/${archive}.tar.xz" \
        --output /tmp/typst.tar.xz \
    && tar -xJf /tmp/typst.tar.xz -C /tmp \
    && install -m 0755 "/tmp/${archive}/typst" /usr/local/bin/typst \
    && typst --version

FROM debian:bookworm-slim
COPY --from=build /out/photobook-go /usr/local/bin/photobook-go
COPY --from=typst /usr/local/bin/typst /usr/local/bin/typst
RUN install -d -o 10001 -g 10001 /work /data
WORKDIR /work
USER 10001:10001
EXPOSE 4000
ENTRYPOINT ["/usr/local/bin/photobook-go"]
CMD ["-addr", "0.0.0.0:4000", "-dsn", "/data/photobook.db"]
