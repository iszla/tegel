# syntax=docker/dockerfile:1

# Built on this machine's platform and cross-compiled, so an ARM image
# (docker buildx build --platform linux/arm64) needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The release tag, for core.Version(): deploy.sh passes it, as the build context has no .git.
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X github.com/iszla/tegel/core.stampedVersion=$VERSION" -o /out/app .
RUN mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
ENV TEGEL_APP_NAME=desk
# Management (health, metrics, log levels) on the container network only:
# compose doesn't publish it, and Caddy doesn't proxy it.
ENV TEGEL_MANAGEMENT_ADDR=:9090
# The app runs as nonroot (65532): the volume starts out owned by it.
COPY --from=build --chown=65532:65532 /out/data /data
ENV TEGEL_DB_PATH=/data/app.db
VOLUME /data
EXPOSE 8080 9090
ENTRYPOINT ["/app"]
