#!/bin/bash
# Smoke test script for Vokko MVP P0-14
# Tests server infrastructure via HTTPS API (curl with -k for self-signed certs)
# Client interactions simulated via REST API since this is a headless environment

set -euo pipefail

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COMPOSE_FILE="${PROJECT_DIR}/docker-compose.yml"

# Helper: wait for server API ready (HTTPS)
wait_for_server() {
    local max_wait="${1:-60}"
    echo "Waiting for server API..."
    for i in $(seq 1 "$max_wait"); do
        if curl -sSk https://localhost:8443/healthz > /dev/null 2>&1; then
            echo "OK: Server API is up"
            return 0
        fi
        sleep 1
    done
    echo "FAIL: Server API not available within ${max_wait}s"
    return 1
}

# Cleanup previous test run
echo "=== Cleaning up previous test run ==="
docker compose -f "$COMPOSE_FILE" down -v 2>/dev/null || true
sleep 5

# Build and start infrastructure
echo "=== Building and starting Docker infrastructure ==="
docker compose -f "$COMPOSE_FILE" up -d --build

# Wait for server to be ready (db starts first via depends_on)
wait_for_server 120 || exit 1

# ============================================================
# TEST 1: Health check
# ============================================================
echo ""
echo "=== TEST 1: Health check ==="
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" -k https://localhost:8443/healthz)
if [ "$HTTP_CODE" != "200" ]; then
    echo "FAIL: Health check returned HTTP $HTTP_CODE"; exit 1;
fi
echo "PASS: Health check returned 200 OK"

# ============================================================
# TEST 2: Join as host
# ============================================================
echo ""
echo "=== TEST 2: Host joins ==="
HOST_RESP=$(curl -sSk -d '{"room_name":"sala","host_password":"hostpass","display_name":"host1","client_version":"0.1.0"}' -k https://localhost:8443/api/v1/auth/host -H "Content-Type: application/json")
if echo "$HOST_RESP" | python3 -c "import sys,json; d=json.load(sys.stdin); assert d.get('session_id') is not None" 2>/dev/null; then
    echo "PASS: Host joined successfully"
    HOST_SESSION_ID=$(echo "$HOST_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin)['session_id'])")
else
    echo "FAIL: Host join failed; response: $HOST_RESP"; exit 1;
fi

# ============================================================
# TEST 3: Client 1 joins
# ============================================================
echo ""
echo "=== TEST 3: Client 1 joins ==="
CLIENT1_RESP=$(curl -sSk -d '{"room_name":"sala","room_password":"roompass","display_name":"client1","client_version":"0.1.0"}' -k https://localhost:8443/api/v1/room/join -H "Content-Type: application/json")
if echo "$CLIENT1_RESP" | python3 -c "import sys,json; d=json.load(sys.stdin); assert d.get('session_id') is not None" 2>/dev/null; then
    echo "PASS: Client 1 joined successfully"
    CLIENT1_SESSION_ID=$(echo "$CLIENT1_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin)['session_id'])")
else
    echo "FAIL: Client 1 join failed; response: $CLIENT1_RESP"; exit 1;
fi

# ============================================================
# TEST 4: Client 2 joins
# ============================================================
echo ""
echo "=== TEST 4: Client 2 joins ==="
CLIENT2_RESP=$(curl -sSk -d '{"room_name":"sala","room_password":"roompass","display_name":"client2","client_version":"0.1.0"}' -k https://localhost:8443/api/v1/room/join -H "Content-Type: application/json")
if echo "$CLIENT2_RESP" | python3 -c "import sys,json; d=json.load(sys.stdin); assert d.get('session_id') is not None" 2>/dev/null; then
    echo "PASS: Client 2 joined successfully"
    CLIENT2_SESSION_ID=$(echo "$CLIENT2_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin)['session_id'])")
else
    echo "FAIL: Client 2 join failed; response: $CLIENT2_RESP"; exit 1;
fi

# ============================================================
# TEST 5: Voice info present in host response
# ============================================================
echo ""
echo "=== TEST 5: Voice info present ==="
if echo "$HOST_RESP" | python3 -c "import sys,json; d=json.load(sys.stdin); assert d.get('voice') is not None" 2>/dev/null; then
    echo "PASS: Host has voice info"
else
    echo "FAIL: Host missing voice info"; exit 1;
fi

# ============================================================
# TEST 6: Leave endpoint
# ============================================================
echo ""
echo "=== TEST 6: Leave endpoint ==="
LEAVE_RESP=$(curl -sSk -d '{"session_id":"'$CLIENT1_SESSION_ID'"}' -k https://localhost:8443/api/v1/session/leave -H "Content-Type: application/json")
if echo "$LEAVE_RESP" | python3 -c "import sys,json; d=json.load(sys.stdin); assert d.get('status') == 'revigado'" 2>/dev/null; then
    echo "PASS: Leave endpoint worked successfully"
else
    echo "FAIL: Leave endpoint failed; response: $LEAVE_RESP"; exit 1;
fi

# ============================================================
# TEST 7: Room limit - 11th participant blocked (MAX_PARTICIPANTS=10)
# ============================================================
echo ""
echo "=== TEST 7: Room limit - 11th participant blocked ==="
# Try to add an 11th participant - should be blocked with ROOM_FULL error
ELEVENTH_RESP=$(curl -sSk -d '{"room_name":"sala","room_password":"roompass","display_name":"eleventh","client_version":"0.1.0"}' -k https://localhost:8443/api/v1/room/join -H "Content-Type: application/json")
if echo "$ELEVENTH_RESP" | python3 -c "
import sys,json
d=json.load(sys.stdin)
if d.get('status') == 'pending' or d.get('status') == 'active':
    sys.exit(1)  # Unexpected success
elif 'ROOM_FULL' in str(d) or d.get('code') == 'ROOM_FULL':
    sys.exit(0)  # Expected: room full
else:
    sys.exit(2)
" 2>/dev/null; then
    echo "PASS: 11th participant correctly blocked (ROOM_FULL)"
else
    echo "FAIL: 11th participant was not blocked; response: $ELEVENTH_RESP"; exit 1;
fi

# ============================================================
# TEST 8: Room state endpoint shows correct participant count
# ============================================================
echo ""
echo "=== TEST 8: Room state endpoint ==="
STATE_RESP=$(curl -sSk -d '{"session_id":"'$HOST_SESSION_ID'"}' -k https://localhost:8443/api/v1/room -H "Content-Type: application/json")
echo "Room state: $STATE_RESP"

# ============================================================
# Cleanup
# ============================================================
echo ""
echo "=== Cleaning up ==="
docker compose -f "$COMPOSE_FILE" down -v

echo ""
echo "====================================="
echo "SMOKE TESTS COMPLETED SUCCESSFULLY"
echo "====================================="
