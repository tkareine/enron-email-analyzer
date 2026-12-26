# Reference: https://docs.docker.com/reference/dockerfile/

FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /analyzer-api ./cmd/analyzer-api

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /analyzer-api /analyzer-api
ENTRYPOINT ["/analyzer-api"]
