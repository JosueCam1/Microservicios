FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go dynamo.go ./
RUN CGO_ENABLED=0 go build -o /orders-api .

FROM debian:bookworm-slim
COPY --from=build /orders-api /usr/local/bin/orders-api
ENV DB_PATH=/data/orders.db
EXPOSE 8002
CMD ["orders-api"]
