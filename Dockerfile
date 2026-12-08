# Stage 1: compile a static binary.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /goseek ./cmd/goseek

# Stage 2: tiny runtime image (no shell, no compiler, runs as non-root).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /goseek /goseek
COPY data/index.gob /data/index.gob
EXPOSE 8080
ENTRYPOINT ["/goseek", "serve", "-index", "/data/index.gob"]
