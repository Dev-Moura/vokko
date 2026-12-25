#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-0.1.0}"
ARCH="amd64"
PKG_NAME="vokko-client"
OUT_DIR="$ROOT/packaging/out"
STAGE="$OUT_DIR/${PKG_NAME}_${VERSION}_${ARCH}"
BIN_SRC="${BIN_SRC:-$ROOT/client/target/release/vokko-client}"

mkdir -p "$OUT_DIR"
rm -rf "$STAGE"

if [ ! -x "$BIN_SRC" ]; then
  echo "==> Building release binary"
  (cd "$ROOT/client" && PATH="$HOME/.cargo/bin:$PATH" cargo build --release --features "gui voice audio" --bin vokko-client)
fi

echo "==> Staging package"
mkdir -p "$STAGE/DEBIAN" "$STAGE/usr/bin" "$STAGE/usr/share/applications" "$STAGE/usr/share/doc/$PKG_NAME"
install -m 0755 "$BIN_SRC" "$STAGE/usr/bin/vokko-client"
install -m 0644 "$ROOT/packaging/debian/vokko-client.desktop" "$STAGE/usr/share/applications/vokko-client.desktop"
install -m 0644 "$ROOT/README.md" "$STAGE/usr/share/doc/$PKG_NAME/README.md"
install -m 0644 "$ROOT/LICENSE" "$STAGE/usr/share/doc/$PKG_NAME/copyright"

cat > "$STAGE/DEBIAN/control" <<CTRL
Package: $PKG_NAME
Version: $VERSION
Section: net
Priority: optional
Architecture: $ARCH
Maintainer: Vokko Project <noreply@example.com>
Depends: libgtk-4-1, libasound2t64 | libasound2, libc6, libgcc-s1, libstdc++6
Homepage: https://github.com/Dev-Moura/vokko
Description: Vokko GTK4 desktop client
 Self-hosted voice chat client built with Rust and GTK4.
CTRL

cat > "$STAGE/DEBIAN/postinst" <<'POST'
#!/bin/sh
set -e
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
exit 0
POST

cat > "$STAGE/DEBIAN/prerm" <<'PRE'
#!/bin/sh
set -e
exit 0
PRE
chmod 0755 "$STAGE/DEBIAN/postinst" "$STAGE/DEBIAN/prerm"

echo "==> Building .deb"
fakeroot dpkg-deb --build "$STAGE" "$OUT_DIR/${PKG_NAME}_${VERSION}_${ARCH}.deb"

echo "==> Package info"
dpkg-deb --info "$OUT_DIR/${PKG_NAME}_${VERSION}_${ARCH}.deb"
echo "==> Package contents (top)"
dpkg-deb --contents "$OUT_DIR/${PKG_NAME}_${VERSION}_${ARCH}.deb" | head -20
echo "==> OK: $OUT_DIR/${PKG_NAME}_${VERSION}_${ARCH}.deb"
