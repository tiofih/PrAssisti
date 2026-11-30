FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/vaultsync ./cmd/vaultsync && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/dedupe ./cmd/dedupe

FROM alpine:3.24
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 app
COPY --from=build /out/server /server
COPY --from=build /out/vaultsync /vaultsync
COPY --from=build /out/dedupe /dedupe
USER app
EXPOSE 8080
ENTRYPOINT ["/server"]
