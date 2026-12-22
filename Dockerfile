FROM golang:1.23-alpine AS builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/traceforge ./cmd/traceforge

FROM alpine:3.21
RUN addgroup -S app && adduser -S app -G app
WORKDIR /app
COPY --from=builder /out/traceforge ./traceforge
COPY migrations ./migrations
COPY web ./web
USER app
EXPOSE 8080
ENTRYPOINT ["./traceforge"]
