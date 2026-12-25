#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
CORE="$ROOT/android/gateway/core"
APP_LIBS="$ROOT/android/gateway/app/libs"
NDK_VERSION="${ANDROID_NDK_VERSION:-28.2.13676358}"

export ANDROID_HOME="${ANDROID_HOME:-$HOME/Android/Sdk}"
export ANDROID_SDK_ROOT="${ANDROID_SDK_ROOT:-$ANDROID_HOME}"
export ANDROID_NDK_HOME="${ANDROID_NDK_HOME:-$ANDROID_HOME/ndk/$NDK_VERSION}"
export PATH="$PATH:$(go env GOPATH)/bin"
export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"

cp "$ROOT/profiles/youtube.json" "$CORE/engine/youtube.json"
mkdir -p "$APP_LIBS"

cd "$CORE"
go test ./...
gomobile bind \
  -androidapi 28 \
  -target android/arm64,android/amd64 \
  -javapkg=com.vpnforfriends \
  -trimpath \
  -ldflags='-s -w -checklinkname=0' \
  -o "$APP_LIBS/vffgateway.aar" \
  ./mobile

echo "wrote $APP_LIBS/vffgateway.aar"
