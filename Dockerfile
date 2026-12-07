FROM golang:1.26.11-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api && \
    CGO_ENABLED=0 go build -o /out/worker ./cmd/worker && \
    CGO_ENABLED=0 go build -o /out/migrate ./cmd/migrate && \
    CGO_ENABLED=0 go build -o /out/demo ./cmd/demo && \
    CGO_ENABLED=0 go build -o /out/retention ./cmd/retention && \
    CGO_ENABLED=0 go build -o /out/encrypt-secrets ./cmd/encrypt-secrets

FROM alpine:3.21
RUN addgroup -S knoxa && adduser -S -G knoxa knoxa
WORKDIR /app
COPY --from=build /out/ /usr/local/bin/
COPY migrations ./migrations
USER knoxa
EXPOSE 8080
CMD ["api"]
