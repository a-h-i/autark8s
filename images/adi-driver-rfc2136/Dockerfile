# The ADI driver autark8s-dns-rfc2136 (adi/drivers/rfc2136), for amd64 and arm64. It runs as a sidecar of the ADI bridge.
# Build: docker buildx build -f images/adi-driver-rfc2136/Dockerfile --build-arg VERSION=<version> .

# Go at mise.lock's pin, for the build host; CI=1 skips mise.toml's postinstall hook.
FROM --platform=$BUILDPLATFORM ghcr.io/jdx/mise:2026.12.15-debian@sha256:e6f6997b8df5a28acc2038182023fe3c8e4f2662adca6364273dad9686f69690 AS build
ARG VERSION=dev TARGETOS TARGETARCH
WORKDIR /src
RUN --mount=type=bind,source=mise.toml,target=/src/mise.toml \
  --mount=type=bind,source=mise.lock,target=/src/mise.lock \
  --mount=type=bind,source=autark8s-tools/mise.toml,target=/src/autark8s-tools/mise.toml \
  mise trust && CI=1 mise install --locked go && ln -s "$(mise where go)" /usr/local/go
ENV PATH=/usr/local/go/bin:$PATH CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src/adi/drivers/rfc2136
COPY adi/ /src/adi/
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/ ./cmd/autark8s-dns-rfc2136

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/ /usr/local/bin/
ENTRYPOINT ["/usr/local/bin/autark8s-dns-rfc2136"]
