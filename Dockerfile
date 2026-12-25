# Build on the native platform and cross-compile, so arm64 needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X github.com/greyeye/tallyman/cmd.Version=${VERSION}" -o /tallyman .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /tallyman /tallyman
# Numeric, so Kubernetes can verify it with runAsNonRoot (a name cannot be checked).
USER 65532:65532
ENTRYPOINT ["/tallyman"]
CMD ["serve"]
