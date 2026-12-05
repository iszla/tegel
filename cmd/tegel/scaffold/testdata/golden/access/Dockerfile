# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
ENV TEGEL_APP_NAME=desk
ENV TEGEL_DB_PATH=/data/app.db
VOLUME /data
EXPOSE 8080 9090
ENTRYPOINT ["/app"]
