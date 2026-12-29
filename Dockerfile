FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bot ./cmd/bot

FROM alpine:3.25
# ca-certificates: HTTPS; su-exec: drop root at startup; sqlite: online backups.
RUN apk add --no-cache ca-certificates su-exec sqlite \
  && adduser -D -H -s /sbin/nologin bot
COPY --from=build /bot /usr/local/bin/bot
COPY docker-entrypoint.sh /usr/local/bin/
ENV DB_PATH=/data/plants.db
VOLUME /data
ENTRYPOINT ["docker-entrypoint.sh"]
