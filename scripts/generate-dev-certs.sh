#!/usr/bin/env bash
set -euo pipefail

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CERTS_DIR="${VOKKO_CERTS_DIR:-${PROJECT_DIR}/.dev-certs}"

mkdir -p "$CERTS_DIR"

if [ -f "$CERTS_DIR/dev-ca.pem" ] && [ -f "$CERTS_DIR/dev-cert.pem" ] && [ -f "$CERTS_DIR/dev-key.pem" ]; then
    exit 0
fi

openssl req -x509 -newkey rsa:2048 -nodes -days 1 \
    -keyout "$CERTS_DIR/dev-ca-key.pem" \
    -out "$CERTS_DIR/dev-ca.pem" \
    -subj "/CN=Vokko Dev CA" \
    -addext "basicConstraints=critical,CA:TRUE" \
    -addext "keyUsage=critical,keyCertSign,cRLSign" >/dev/null 2>&1

openssl req -newkey rsa:2048 -nodes \
    -keyout "$CERTS_DIR/dev-key.pem" \
    -out "$CERTS_DIR/dev-cert.csr" \
    -subj "/CN=localhost" >/dev/null 2>&1

cat > "$CERTS_DIR/dev-cert.ext" <<EXT
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth
subjectAltName=DNS:localhost,IP:127.0.0.1
EXT

openssl x509 -req -in "$CERTS_DIR/dev-cert.csr" \
    -CA "$CERTS_DIR/dev-ca.pem" \
    -CAkey "$CERTS_DIR/dev-ca-key.pem" \
    -CAcreateserial \
    -out "$CERTS_DIR/dev-cert.pem" \
    -days 1 -extfile "$CERTS_DIR/dev-cert.ext" >/dev/null 2>&1

rm -f "$CERTS_DIR/dev-cert.csr" "$CERTS_DIR/dev-cert.ext"
