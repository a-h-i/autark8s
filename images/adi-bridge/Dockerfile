# The ADI bridge and the DNS drivers of this repository (adi/bridge, adi/drivers).
# Build: docker buildx build -f images/adi-bridge/Dockerfile --build-arg VERSION=<version> .

# Go at mise.toml's version; Renovate moves both.
FROM docker.io/library/golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS build
ARG VERSION=dev
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src/adi
COPY adi/ ./
RUN mkdir /out \
  && for command in bridge/cmd/adi-bridge drivers/*/cmd/autark8s-dns-*; do \
    go build -C "${command%/cmd/*}" -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/ "./cmd/${command##*/}" || exit 1; \
  done

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/ /usr/local/bin/
ENTRYPOINT ["/usr/local/bin/adi-bridge"]
