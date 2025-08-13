FROM golang:1.22-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o etl main.go

FROM gcr.io/distroless/base-debian12
WORKDIR /app
COPY --from=build /app/etl /app/etl
VOLUME ["/data"]
ENTRYPOINT ["/app/etl"]
