# syntax=docker/dockerfile:1
FROM node:24-alpine AS frontend
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS backend
WORKDIR /src
COPY go.mod ./
COPY main.go ./
COPY internal ./internal
COPY --from=frontend /src/frontend-dist ./frontend-dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/wallpaperunpack .

FROM alpine:3.23
RUN addgroup -S app && adduser -S -G app app && mkdir -p /data && chown app:app /data
COPY --from=backend /out/wallpaperunpack /usr/local/bin/wallpaperunpack
USER app
ENV LISTEN_ADDR=:3178 DATA_DIR=/data
EXPOSE 3178
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD wget -qO- http://127.0.0.1:3178/api/healthz || exit 1
ENTRYPOINT ["wallpaperunpack"]
