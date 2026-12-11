# syntax=docker/dockerfile:1

# 1) Build the frontend.
FROM node:20-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json* ./
RUN npm install
COPY web/ ./
RUN npm run build

# 2) Build the Go binary with the embedded SPA.
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
# Bring in the freshly built SPA so go:embed picks it up.
COPY --from=web /web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" -o /out/mc-panel ./cmd/server

# 3) Runtime: needs a JRE to launch Minecraft servers, plus the docker CLI so
#    Mod Studio can run builds in sibling containers (mount the host socket).
FROM eclipse-temurin:21-jre
WORKDIR /app
RUN apt-get update \
    && apt-get install -y --no-install-recommends docker.io \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/mc-panel /usr/local/bin/mc-panel
ENV DATA_DIR=/data \
    HTTP_ADDR=:8080
VOLUME ["/data"]
EXPOSE 8080 25565-25600
ENTRYPOINT ["/usr/local/bin/mc-panel"]
