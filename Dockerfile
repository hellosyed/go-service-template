# syntax=docker/dockerfile:1
# The Go version here has to be at least the one in go.mod, or the build stops.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/go-service-template ./cmd/go-service-template

# No shell and no package manager, only CA certificates, time zones and a user.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/go-service-template /go-service-template
# As a number, so that Kubernetes can tell that it isn't root.
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/go-service-template"]
