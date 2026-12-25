FROM golang:1.27-alpine AS builder

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY migrations/ ./migrations/

RUN go build -o vokko-server ./cmd/server/ && \
    go build -o vokko-migrate ./cmd/migrate/

FROM alpine:3.20

RUN apk add --no-cache ca-certificates

WORKDIR /app

COPY --from=builder /build/vokko-server /build/vokko-migrate ./
COPY --from=builder /build/migrations ./migrations

EXPOSE 8443 8444

CMD ["./vokko-server"]