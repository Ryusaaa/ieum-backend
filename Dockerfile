FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/ieum-api ./cmd/api

FROM alpine:3.20
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 ieum
USER ieum
WORKDIR /app
COPY --from=builder /out/ieum-api /app/ieum-api
EXPOSE 8080
ENTRYPOINT ["/app/ieum-api"]
