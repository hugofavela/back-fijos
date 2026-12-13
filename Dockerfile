FROM golang:1.26-bookworm AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /server /server
ENV PORT=8080 MAX_CONCURRENT_REQUESTS=1 GOMEMLIMIT=340MiB WRITE_TIMEOUT=160s
EXPOSE 8080
ENTRYPOINT ["/server"]
