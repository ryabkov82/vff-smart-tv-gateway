#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SRC="$ROOT/assets/icon/icon.svg"
OUT="$ROOT/assets/icon"
GUI="$ROOT/cmd/gui"

if ! command -v rsvg-convert >/dev/null; then
  echo "rsvg-convert is required" >&2
  exit 1
fi
if ! command -v convert >/dev/null; then
  echo "ImageMagick convert is required" >&2
  exit 1
fi

mkdir -p "$OUT"
for size in 16 24 32 48 64 128 256; do
  rsvg-convert -w "$size" -h "$size" "$SRC" -o "$OUT/icon-${size}.png"
done

convert \
  "$OUT/icon-16.png" \
  "$OUT/icon-24.png" \
  "$OUT/icon-32.png" \
  "$OUT/icon-48.png" \
  "$OUT/icon-64.png" \
  "$OUT/icon-128.png" \
  "$OUT/icon-256.png" \
  "$OUT/icon.ico"

cp "$OUT/icon.ico" "$GUI/icon.ico"
cp "$OUT/icon-256.png" "$GUI/icon-256.png"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
cat > "$TMP/main.go" <<'EOF'
package main

import (
	"fmt"
	"os"

	"github.com/tc-hib/winres"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: gen-syso icon.ico out.syso")
		os.Exit(2)
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	ico, err := winres.LoadICO(f)
	if err != nil {
		panic(err)
	}
	rs := winres.ResourceSet{}
	if err := rs.SetIcon(winres.ID(3), ico); err != nil {
		panic(err)
	}
	out, err := os.Create(os.Args[2])
	if err != nil {
		panic(err)
	}
	defer out.Close()
	if err := rs.WriteObject(out, winres.ArchAMD64); err != nil {
		panic(err)
	}
}
EOF
(
  cd "$TMP"
  go mod init gensyso >/dev/null
  go get github.com/tc-hib/winres@v0.3.1 >/dev/null
  go run . "$OUT/icon.ico" "$GUI/rsrc_windows_amd64.syso"
)
echo "Icon assets written to $OUT and $GUI"
