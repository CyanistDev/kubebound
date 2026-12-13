# KubeBound image: build the web UI, build the Go binary, then a small
# Alpine runtime with basic tools (bash, curl, coreutils) for debugging.
# Runs as non-root uid/gid 10001 (or any random uid in group 0, OpenShift) with a read-only root filesystem.
# The bundled database (default) lives in /data: mount a volume there.
# License: PolyForm Noncommercial 1.0.0; the license texts of everything bundled are in /usr/share/licenses/kubebound.

# 1. Web UI
FROM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build
# License texts of the UI's runtime packages (build/npm-licenses.mjs).
COPY build/npm-licenses.mjs /build/
RUN node /build/npm-licenses.mjs > /web/npm-licenses.txt

# 2. Go binary (the UI is embedded from web/dist)
FROM golang:1.26-alpine AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/kubebound ./cmd/kubebound \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/kubebound-files ./cmd/kubebound-files
# License texts of the Go modules in the binaries (build/go-licenses.sh), with the UI's, in one notices file.
COPY --from=web /web/npm-licenses.txt /tmp/
RUN mkdir -p /out/licenses && cp LICENSE /out/licenses/LICENSE \
 && { cat build/NOTICE-HEADER.txt; sh build/go-licenses.sh; cat /tmp/npm-licenses.txt; } > /out/licenses/THIRD-PARTY-NOTICES.txt

# 3. Runtime
FROM alpine:3.22
RUN apk add --no-cache bash coreutils curl ca-certificates tzdata \
 && addgroup -g 10001 kubebound \
 && adduser -D -H -u 10001 -G kubebound -s /sbin/nologin kubebound \
 && mkdir -p /data && chown 10001:0 /data && chmod 770 /data
# /data belongs to group 0 and is group-writable: OpenShift runs the container with a random user id in group 0.
COPY --from=build /out/kubebound /out/kubebound-files /usr/local/bin/
COPY --from=build /out/licenses /usr/share/licenses/kubebound/
LABEL org.opencontainers.image.licenses="PolyForm-Noncommercial-1.0.0" \
      org.opencontainers.image.source="https://github.com/CyanistDev/kubebound"
USER 10001:10001
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/kubebound"]
