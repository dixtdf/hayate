FROM --platform=$BUILDPLATFORM node:24-alpine AS ui
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci --no-fund --no-audit
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/hayate-server ./cmd/hayate-server
COPY internal ./internal
COPY web/embed.go ./web/
COPY --from=ui /src/web/dist ./web/dist
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /hayate ./cmd/hayate-server

FROM alpine:3.23
RUN mkdir /data && chown 10001:10001 /data
COPY --from=server /hayate /usr/bin/hayate
USER 10001:10001
EXPOSE 8585
ENTRYPOINT ["/usr/bin/hayate","-listen",":8585","-data","/data"]
