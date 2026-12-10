FROM debian:trixie-slim AS conversion-tools
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libvips-tools poppler-utils tzdata \
    && rm -rf /var/lib/apt/lists/*

FROM golang:1.26-trixie AS go-toolchain

FROM conversion-tools AS test
COPY --from=go-toolchain /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}"
RUN apt-get update \
    && apt-get install -y --no-install-recommends chromium \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal

FROM go-toolchain AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=${VERSION}" -o /garage ./cmd/garage

FROM conversion-tools AS runtime
ARG VERSION=dev
LABEL org.opencontainers.image.source="https://github.com/Kpeguero16/garage-manager" \
      org.opencontainers.image.version="${VERSION}"
COPY --from=build /garage /usr/local/bin/garage
RUN install -d -m 0700 -o 10001 -g 10001 /data
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["garage"]
CMD ["-addr", ":8080", "-data", "/data"]
