# --- сборка ---
FROM golang:1.25-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
# Кэш модулей переживает пересборки; повторы — на случай обрывов сети.
RUN --mount=type=cache,target=/go/pkg/mod \
    for i in 1 2 3 4 5; do go mod download && exit 0; echo "повтор go mod download ($i)"; sleep 3; done; exit 1

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/bmath ./cmd/server

# --- запуск: минимальный образ без shell, от непривилегированного пользователя ---
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/bmath /bmath
ENV PORT=8080
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/bmath"]
