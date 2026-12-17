FROM golang:1.26.0-bookworm AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/per-public-ipfs-provider ./cmd/per-public-ipfs-provider

FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY --from=build /out/per-public-ipfs-provider /usr/local/bin/per-public-ipfs-provider
ENV PER_PROVIDER_DATA_DIR=/tmp/per-public-ipfs-provider
EXPOSE 8080 10000
ENTRYPOINT ["/usr/local/bin/per-public-ipfs-provider"]
