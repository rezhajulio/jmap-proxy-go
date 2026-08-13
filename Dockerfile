FROM golang:1.25-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
ARG CACHEBUST=1
COPY . .
RUN CGO_ENABLED=0 go build -o /jmap-proxy-go ./cmd/jmap-proxy-go

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=builder /jmap-proxy-go /usr/local/bin/jmap-proxy-go

ENV BASE_URL=http://localhost:9000
EXPOSE 9000
VOLUME /data

CMD ["sh", "-c", "exec jmap-proxy-go serve -addr :9000 -base-url \"${BASEURL:-$BASE_URL}\" -db /data/jmap-proxy.db -master-key-file /data/master.key -auto-provision-host \"$AUTO_PROVISION_HOST\""]
