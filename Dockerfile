# Builds the Hub and puts it into a small Debian 13 image without a shell.
FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /usp-hub ./cmd/usp-hub
RUN mkdir /data

# Only the program, to copy it out: docker build --target binary --output dist .
FROM scratch AS binary
COPY --from=build /usp-hub /

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /usp-hub /usp-hub
COPY --from=build --chown=nonroot:nonroot /data /data
EXPOSE 8080 8642
ENTRYPOINT ["/usp-hub", "-panels", "/config/panels.json", "-data", "/data"]
