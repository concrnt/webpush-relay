FROM golang:latest AS builder
WORKDIR /work

ARG VERSION
# golang:latest may lag behind go.mod's minimum version; let go download the
# exact toolchain go.mod requires instead of failing on a stale base image.
ENV GOTOOLCHAIN=auto

COPY ./go.mod ./go.sum ./
RUN go mod download && go mod verify
COPY ./ ./
RUN VERSION=${VERSION:-$(git describe --always --dirty 2>/dev/null || echo unknown)} \
 && BUILD_MACHINE=$(uname -srmo) \
 && BUILD_TIME=$(date) \
 && GO_VERSION=$(go version) \
 && go build -ldflags "-s -w -X main.version=${VERSION} -X \"main.buildMachine=${BUILD_MACHINE}\" -X \"main.buildTime=${BUILD_TIME}\" -X \"main.goVersion=${GO_VERSION}\"" -o webpush-relay ./cmd/webpush-relay

# ---------------------------------
FROM ubuntu:latest AS certificates

RUN apt-get update && apt-get install -y ca-certificates

# ---------------------------------
FROM ubuntu:latest

COPY --from=builder /work/webpush-relay /usr/local/bin
COPY --from=certificates /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt

EXPOSE 8000

CMD ["webpush-relay"]
