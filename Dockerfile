FROM golang:1.22-bookworm AS build

WORKDIR /src
COPY go.mod ./
COPY . .

# Note: go.sum will be generated during build if missing.
RUN go mod download
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/reelvault ./cmd/server

FROM debian:bookworm-slim

RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates ffmpeg python3-pip \
  && python3 -m pip install --no-cache-dir --upgrade yt-dlp \
  && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=build /out/reelvault /app/reelvault

ENV HTTP_ADDR=:8080
EXPOSE 8080

CMD ["/app/reelvault"]
