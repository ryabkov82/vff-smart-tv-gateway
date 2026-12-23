#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="${VERSION:-v0.1.0-beta.2}"
COMMIT="${COMMIT:-$(git -C "$ROOT" rev-parse HEAD)}"
OUT_ROOT="${1:-$ROOT/dist/$VERSION}"
case "$OUT_ROOT" in
  /*) ;;
  *) OUT_ROOT="$PWD/$OUT_ROOT" ;;
esac
STAGE="$OUT_ROOT/stage"
ZIP_NAME="vff-smart-tv-gateway-${VERSION}-windows-amd64.zip"
GO_BIN="${GO_BIN:-go}"

rm -rf "$OUT_ROOT"
mkdir -p "$STAGE/profiles" "$STAGE/licenses" "$OUT_ROOT/licenses"
export GOTOOLCHAIN=local
export CGO_ENABLED=0
GOOS=windows GOARCH=amd64 "$GO_BIN" build -trimpath -o "$STAGE/gateway.exe" "$ROOT/cmd/gateway"
GOOS=windows GOARCH=amd64 "$GO_BIN" build -tags production -trimpath -ldflags "-H windowsgui" -o "$STAGE/gateway-gui.exe" "$ROOT/cmd/gui"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
ZIP="$TMP/Xray-windows-64.zip"
curl -fsSL "https://github.com/XTLS/Xray-core/releases/download/v26.12.22/Xray-windows-64.zip" -o "$ZIP"
echo "911102b2e68f91e38c44a54081657c25c586a1f4119a809b68e24c2e382a369d  $ZIP" | sha256sum -c -
unzip -p "$ZIP" xray.exe > "$STAGE/xray.exe"
echo "ae822a90c80378365c4656b6606b3f226d36aa7cd4c1255c37fb8f031fcab3eb  $STAGE/xray.exe" | sha256sum -c -

cp "$ROOT/LICENSE" "$ROOT/NOTICE" "$ROOT/THIRD_PARTY.md" "$ROOT/README.md" "$STAGE/"
cp "$ROOT/profiles/youtube.json" "$STAGE/profiles/"
cp "$ROOT/licenses/"* "$STAGE/licenses/"
chmod u+w "$STAGE/licenses/"*

cat > "$STAGE/RUN.txt" <<EOF
VFF Smart TV Gateway ${VERSION}

Это публичный beta-пакет Windows amd64, собранный из коммита ${COMMIT}.
Цифровой подписи Authenticode нет. Происхождение артефактов GitHub Actions
можно проверить аттестацией сборки, если пакет получен из этого workflow.

Запуск:
1. Распакуйте ZIP в отдельный каталог.
2. Сверьте SHA256SUMS.
3. Для GUI запустите gateway-gui.exe. Для CLI откройте командную строку в этом каталоге.
4. Обычно нужен запуск от имени администратора для портов 53 и 443.
5. Не отключайте firewall. При необходимости разрешите только gateway.exe или gateway-gui.exe в частной сети.

Удаление:
1. Остановите шлюз: закройте GUI или нажмите Ctrl+C в CLI.
2. На телевизоре верните штатный DNS.
3. Удалите каталог распакованного пакета.
4. Удалите %LOCALAPPDATA%\\VFFSmartTVGateway, если нужно стереть настройки и секреты.
5. Удалите правило firewall, если вы его создавали.

Пользовательские настройки и подписки в пакет не входят.
macOS и Catalina этим пакетом не поддерживаются.
EOF

(
  cd "$STAGE"
  sha256sum gateway.exe gateway-gui.exe xray.exe LICENSE NOTICE README.md RUN.txt THIRD_PARTY.md profiles/youtube.json licenses/* > SHA256SUMS
)

python3 "$ROOT/scripts/generate-sbom.py" "$STAGE/sbom.spdx.json" "$VERSION" "$COMMIT" "$STAGE"
(
  cd "$STAGE"
  python3 -m zipfile -c "$OUT_ROOT/$ZIP_NAME" .
)

cp "$ROOT/LICENSE" "$ROOT/NOTICE" "$ROOT/THIRD_PARTY.md" "$ROOT/README.md" "$STAGE/RUN.txt" "$STAGE/sbom.spdx.json" "$OUT_ROOT/"
cp "$ROOT/licenses/"* "$OUT_ROOT/licenses/"
cp "$STAGE/SHA256SUMS" "$OUT_ROOT/SHA256SUMS.package"
(
  cd "$OUT_ROOT"
  sha256sum "$ZIP_NAME" LICENSE NOTICE README.md RUN.txt THIRD_PARTY.md sbom.spdx.json SHA256SUMS.package licenses/* > SHA256SUMS
)
rm -rf "$STAGE"
echo "Windows delivery written to $OUT_ROOT"
