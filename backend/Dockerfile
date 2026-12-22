FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/api ./cmd/worker ./cmd/admin

# Una sola imagen para app, worker y migrate: cambia el comando (deploy/deploy-produccion/compose.yml).
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=arigaio/atlas:1.4.7-community /atlas ./
COPY --from=build /out/ ./
COPY atlas.hcl ./
COPY migrations ./migrations
USER 10001:10001
EXPOSE 8000
CMD ["/app/api"]
