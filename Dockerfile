FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /watcher .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && addgroup -S watcher && adduser -S -G watcher watcher && mkdir /data && chown watcher:watcher /data
COPY --from=build /watcher /usr/local/bin/watcher
USER watcher
ENV STATE_FILE=/data/state.json
ENTRYPOINT ["/usr/local/bin/watcher"]
