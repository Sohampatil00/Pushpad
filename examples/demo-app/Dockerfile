FROM golang:1.27-alpine AS builder
WORKDIR /src
COPY main.go .
RUN CGO_ENABLED=0 go build -o /demo-app main.go

FROM alpine:3.22
COPY --from=builder /demo-app /demo-app
EXPOSE 8080
USER 65532:65532
CMD ["/demo-app"]
