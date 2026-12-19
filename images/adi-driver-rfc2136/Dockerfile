# The ADI driver autark8s-dns-rfc2136 (adi/drivers/rfc2136), for amd64 and arm64. It runs as a sidecar of the ADI bridge.
# Build: docker buildx build -f images/adi-driver-rfc2136/Dockerfile --build-arg VERSION=<version> .

# Go at mise.toml's version; Renovate moves both.
FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS build
ARG VERSION=dev TARGETOS TARGETARCH
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src/adi/drivers/rfc2136
COPY adi/ /src/adi/
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/ ./cmd/autark8s-dns-rfc2136

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/ /usr/local/bin/
ENTRYPOINT ["/usr/local/bin/autark8s-dns-rfc2136"]
