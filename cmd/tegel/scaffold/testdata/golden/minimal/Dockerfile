# syntax=docker/dockerfile:1

# Built on this machine's platform and cross-compiled, so an ARM image
# (docker buildx build --platform linux/arm64) needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/app .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
ENV TEGEL_APP_NAME=minimal
# Management (health, metrics, log levels) on the container network only:
# compose doesn't publish it, and Caddy doesn't proxy it.
ENV TEGEL_MANAGEMENT_ADDR=:9090
EXPOSE 8080 9090
ENTRYPOINT ["/app"]
