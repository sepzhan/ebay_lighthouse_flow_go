# ── Stage 1: Build the Go binary ─────────────────────────────────────────────
FROM golang:1.26-alpine AS builder
WORKDIR /build
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -mod=vendor -ldflags="-w -s" -o lighthouse-flow-go .

# ── Stage 2: Install eBay root CA ─────────────────────────────────────────────
FROM alpine:3.22 AS certs
RUN apk update && apk upgrade && apk add --no-cache ca-certificates wget curl
RUN wget http://installsvc.vip.ebay.com/packages/ebay_cert/eBayROOT.tar.gz && \
    tar -xvf eBayROOT.tar.gz --no-same-owner && \
    rm eBayROOT.tar.gz && \
    mkdir -p /usr/local/share/ca-certificates && \
    cp eBayROOT/eBay_Root_CA.crt /usr/local/share/ca-certificates/eBay_ROOT_CA.crt && \
    chmod 644 /usr/local/share/ca-certificates/eBay_ROOT_CA.crt && \
    update-ca-certificates

# ── Stage 3: Alpine runtime (curl available for health-checks / scripts) ──────
FROM alpine:3.22
RUN apk update && apk upgrade && apk add --no-cache curl ca-certificates
COPY --from=certs /usr/local/share/ca-certificates/eBay_ROOT_CA.crt /usr/local/share/ca-certificates/eBay_ROOT_CA.crt
RUN update-ca-certificates
COPY --from=builder /build/lighthouse-flow-go /lighthouse-flow-go
USER 65532:65532
EXPOSE 8081
ENTRYPOINT ["/lighthouse-flow-go"]
