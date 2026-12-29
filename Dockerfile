# Operator image: the manager plus the instance manager binary.
#
#   docker build -t tarantool-operator:dev .
#
# The runtime image keeps a shell and cp on purpose. The install-tarantool-im
# init container copies /tarantool-im into every Tarantool pod with cp.
ARG GO_VERSION=1.26
ARG ALPINE_VERSION=3.21

FROM golang:${GO_VERSION} AS builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
      go build -trimpath -ldflags="-s -w" -o /out/manager ./cmd/manager && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
      go build -trimpath -ldflags="-s -w" -o /out/tarantool-im ./cmd/instance-manager

FROM alpine:${ALPINE_VERSION} AS runtime
RUN apk add --no-cache ca-certificates
COPY --from=builder /out/manager /manager
COPY --from=builder /out/tarantool-im /tarantool-im
USER 65532:65532
ENTRYPOINT ["/manager"]
