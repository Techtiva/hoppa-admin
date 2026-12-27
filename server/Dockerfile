# Build context is the repository root:  docker build -f server/Dockerfile .
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY libs ./libs
COPY server ./server
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/hoppa-server ./server

FROM alpine:3.22
# msitools: wixl builds the MSI installers of Administration > Clients.
RUN apk add --no-cache ca-certificates tzdata msitools \
 && adduser -D -H -u 10001 hoppa \
 && mkdir /data && chown hoppa /data
COPY --from=build /out/hoppa-server /app/hoppa-server
USER hoppa
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["/app/hoppa-server"]
