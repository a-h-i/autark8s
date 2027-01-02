# The ADI driver autark8s-dns-cloudflare (adi/drivers/cloudflare), for amd64 and arm64. It runs as a sidecar of the ADI bridge.
# Build: docker buildx build -f images/adi-driver-cloudflare/Dockerfile --build-arg VERSION=<version> .

# Go at images/go/mise.lock's pin, for the build host.
FROM --platform=$BUILDPLATFORM ghcr.io/jdx/mise:2026.12.23-debian@sha256:dcd1fc6a2c7bf83893fc44e124544209e86879027d2b7e693b879e8369e50571 AS build
ARG VERSION=dev TARGETOS TARGETARCH
WORKDIR /src
RUN --mount=type=bind,source=images/go/mise.toml,target=/src/mise.toml \
  --mount=type=bind,source=images/go/mise.lock,target=/src/mise.lock \
  mise trust && mise install --locked go && ln -s "$(mise where go)" /usr/local/go
ENV PATH=/usr/local/go/bin:$PATH CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src/adi/drivers/cloudflare
COPY adi/ /src/adi/
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/ ./cmd/autark8s-dns-cloudflare

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/ /usr/local/bin/
ENTRYPOINT ["/usr/local/bin/autark8s-dns-cloudflare"]
