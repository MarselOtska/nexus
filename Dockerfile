FROM node:24-bookworm-slim AS dashboard
WORKDIR /ui
COPY apps/dashboard/package*.json ./
RUN npm ci
COPY apps/dashboard/ .
RUN npm run build
FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY apps/edge-gateway apps/edge-gateway
RUN go build -o /nexus ./apps/edge-gateway
FROM debian:bookworm-slim
WORKDIR /data
COPY --from=build /nexus /nexus
ENTRYPOINT ["/nexus"]
COPY --from=dashboard /ui/dist /web
