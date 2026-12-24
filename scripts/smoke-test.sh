#!/bin/bash
# Smoke test script for Vokko MVP P0-14
# Tests server infrastructure via HTTPS API (curl with -k for self-signed certs)
# Client interactions simulated via REST API since this is a headless environment

set -euo pipefail

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COMPOSE_FILE="${PROJECT_DIR}/docker-compose.yml"
CERTS_DIR="${PROJECT_DIR}/.dev-certs"

export POSTGRES_PASSWORD="${POSTGRES_PASSWORD:-sala}"
export ROOM_NAME="${ROOM_NAME:-sala}"
export ROOM_PASSWORD="${ROOM_PASSWORD:-roompass}"
export HOST_PASSWORD="${HOST_PASSWORD:-hostpass}"
export JWT_SECRET="${JWT_SECRET:-$(openssl rand -hex 32)}"
export VOKKO_CERTS_DIR="$CERTS_DIR"

cleanup() {
    docker compose -f "$COMPOSE_FILE" down -v >/dev/null 2>&1 || true
}
trap cleanup EXIT

generate_dev_certs() {
    if [ ! -f "$CERTS_DIR/dev-cert.pem" ] || [ ! -f "$CERTS_DIR/dev-key.pem" ]; then
        mkdir -p "$CERTS_DIR"
        openssl req -x509 -newkey rsa:2048 -nodes -days 1 \
            -keyout "$CERTS_DIR/dev-key.pem" \
            -out "$CERTS_DIR/dev-cert.pem" \
            -subj "/CN=localhost" \
            -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" >/dev/null 2>&1
        echo "OK: Certificados dev gerados em $CERTS_DIR"
    fi
}

wait_for_server() {
    local max_wait="${1:-120}"
    echo "Waiting for server API (/readyz)..."
    for i in $(seq 1 "$max_wait"); do
        if curl -sSk https://localhost:8443/readyz >/dev/null 2>&1; then
            echo "OK: Server API is up and database is ready"
            return 0
        fi
        sleep 1
    done
    echo "FAIL: Server API not available within ${max_wait}s"
    return 1
}

echo "=== Cleaning up previous test run ==="
cleanup
sleep 2

generate_dev_certs

echo "=== Building and starting Docker infrastructure ==="
docker compose -f "$COMPOSE_FILE" up -d --build

wait_for_server 120 || {
    docker compose -f "$COMPOSE_FILE" logs --tail 80
    exit 1
}

echo ""
echo "=== TEST 1: Health check ==="
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" -k https://localhost:8443/healthz)
if [ "$HTTP_CODE" != "200" ]; then
    echo "FAIL: Health check returned HTTP $HTTP_CODE"; exit 1;
fi
echo "PASS: Health check returned 200 OK"

echo ""
echo "=== TEST 2: Host joins ==="
HOST_RESP=$(curl -sSk -d '{"room_name":"sala","host_password":"hostpass","display_name":"host1","client_version":"0.1.0"}' -k https://localhost:8443/api/v1/auth/host -H "Content-Type: application/json")
if echo "$HOST_RESP" | python3 -c "import sys,json; d=json.load(sys.stdin); assert d.get('session_id') is not None" 2>/dev/null; then
    echo "PASS: Host joined successfully"
    HOST_SESSION_ID=$(echo "$HOST_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin)['session_id'])")
else
    echo "FAIL: Host join failed; response: $HOST_RESP"; exit 1;
fi

echo ""
echo "=== TEST 3: Client 1 joins ==="
CLIENT1_RESP=$(curl -sSk -d '{"room_name":"sala","room_password":"roompass","display_name":"client1","client_version":"0.1.0"}' -k https://localhost:8443/api/v1/room/join -H "Content-Type: application/json")
if echo "$CLIENT1_RESP" | python3 -c "import sys,json; d=json.load(sys.stdin); assert d.get('session_id') is not None" 2>/dev/null; then
    echo "PASS: Client 1 joined successfully"
    CLIENT1_SESSION_ID=$(echo "$CLIENT1_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin)['session_id'])")
else
    echo "FAIL: Client 1 join failed; response: $CLIENT1_RESP"; exit 1;
fi

echo ""
echo "=== TEST 4: Client 2 joins ==="
CLIENT2_RESP=$(curl -sSk -d '{"room_name":"sala","room_password":"roompass","display_name":"client2","client_version":"0.1.0"}' -k https://localhost:8443/api/v1/room/join -H "Content-Type: application/json")
if echo "$CLIENT2_RESP" | python3 -c "import sys,json; d=json.load(sys.stdin); assert d.get('session_id') is not None" 2>/dev/null; then
    echo "PASS: Client 2 joined successfully"
    CLIENT2_SESSION_ID=$(echo "$CLIENT2_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin)['session_id'])")
else
    echo "FAIL: Client 2 join failed; response: $CLIENT2_RESP"; exit 1;
fi

echo ""
echo "=== TEST 5: Voice info present in host response ==="
if echo "$HOST_RESP" | python3 -c "import sys,json; d=json.load(sys.stdin); assert d.get('voice') is not None" 2>/dev/null; then
    echo "PASS: Host has voice info"
else
    echo "FAIL: Host missing voice info"; exit 1;
fi

echo ""
echo "=== TEST 6: Leave endpoint ==="
LEAVE_RESP=$(curl -sSk -X POST "https://localhost:8443/api/v1/session/leave?session_id=$CLIENT1_SESSION_ID")
if echo "$LEAVE_RESP" | python3 -c "import sys,json; d=json.load(sys.stdin); assert d.get('status') == 'revogado'" 2>/dev/null; then
    echo "PASS: Leave endpoint worked successfully"
else
    echo "FAIL: Leave endpoint failed; response: $LEAVE_RESP"; exit 1;
fi

echo ""
echo "=== TEST 7: Host approves pending requests up to MAX_PARTICIPANTS ==="
HOST_TOKEN=$(echo "$HOST_RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["session_token"])')
for i in $(seq 1 9); do
    REQ_RESP=$(curl -sSk -d "{\"room_name\":\"sala\",\"room_password\":\"roompass\",\"display_name\":\"member$i\",\"client_version\":\"0.1.0\"}" -k https://localhost:8443/api/v1/room/join -H "Content-Type: application/json")
    REQ_ID=$(echo "$REQ_RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["join_request_id"])')
    APPROVE_RESP=$(curl -sSk -X POST -H "Authorization: Bearer $HOST_TOKEN" "https://localhost:8443/api/v1/room/requests/$REQ_ID/approve")
    if ! echo "$APPROVE_RESP" | python3 -c 'import sys,json; d=json.load(sys.stdin); assert d.get("status")=="approved" and d.get("voice") is not None' 2>/dev/null; then
        echo "FAIL: Aprovação de member$i falhou; response: $APPROVE_RESP"; exit 1;
    fi
done
echo "PASS: 9 participantes aprovados (10 ativos incluindo o host)"

echo ""
echo "=== TEST 8: 11th participant blocked by ROOM_FULL ==="
ELEVENTH_RESP=$(curl -sSk -d '{"room_name":"sala","room_password":"roompass","display_name":"eleventh","client_version":"0.1.0"}' -k https://localhost:8443/api/v1/room/join -H "Content-Type: application/json")
ELEVENTH_ID=$(echo "$ELEVENTH_RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["join_request_id"])')
FULL_RESP=$(curl -sSk -X POST -H "Authorization: Bearer $HOST_TOKEN" "https://localhost:8443/api/v1/room/requests/$ELEVENTH_ID/approve")
if echo "$FULL_RESP" | python3 -c 'import sys,json; d=json.load(sys.stdin); assert d.get("error",{}).get("code")=="ROOM_FULL"' 2>/dev/null; then
    echo "PASS: 11º participante bloqueado (ROOM_FULL)"
else
    echo "FAIL: 11º participante não foi bloqueado; response: $FULL_RESP"; exit 1;
fi

echo ""
echo "=== TEST 9: Room state endpoint ==="
STATE_RESP=$(curl -sSk -H "Authorization: Bearer $HOST_TOKEN" "https://localhost:8443/api/v1/room")
echo "Room state: $STATE_RESP"
if ! echo "$STATE_RESP" | python3 -c 'import sys,json; d=json.load(sys.stdin); r=d.get("room",{}); assert r.get("max_participants")==10 and r.get("participant_count")==10' 2>/dev/null; then
    echo "FAIL: Room state inválido"; exit 1;
fi
echo "PASS: Room state reportou 10 participantes ativos"

echo ""
echo "====================================="
echo "SMOKE TESTS COMPLETED SUCCESSFULLY"
echo "====================================="
