# Builds the api, worker and export binaries into one small image.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/export ./cmd/export

FROM alpine:3.22
# ffmpeg is a separate CLI (LGPL/GPL build from Alpine), not linked. See NOTICE.
RUN apk add --no-cache ffmpeg ca-certificates && adduser -D -u 10001 bvi
COPY --from=build /out/ /usr/local/bin/
USER bvi
EXPOSE 8080
CMD ["api"]
