#!/bin/sh
# Android's verifier rejects a method whose compiled code runs out of its 256 registers, and the
# app crashes when it first loads that class (the System page did, 2026-12-13: a VerifyError at
# a closure built with v255). Unit tests run on the desktop JVM and never see it. This builds the
# debug APK and fails when any of Bench's methods uses LIMIT registers or more.
#   sh .bench/android-dex.sh   -> 0 under the limit, 1 a method at or over it (named), 2 could not look
LIMIT=${DEX_REGISTER_LIMIT:-240}
ROOT=$(cd "$(dirname "$0")/.." && pwd) || exit 2
APP=$ROOT/apps/android
DD=$(ls "${ANDROID_HOME:-/home/dev/android-sdk}"/build-tools/*/dexdump 2>/dev/null | tail -1)
[ -x "$DD" ] || { echo "dexdump not found"; exit 2; }
(cd "$APP" && JAVA_HOME=${JAVA_HOME_ANDROID:-/home/dev/.toolchain/jdk-17.0.21.1+2} ./gradlew assembleDebug --offline -q) >/dev/null 2>&1 || { echo "the debug APK did not build"; exit 2; }
APK=$APP/app/build/outputs/apk/debug/app-debug.apk
W=$(mktemp -d "${TMPDIR:-/tmp}/dex.XXXXXX") || exit 2
trap 'rm -rf "$W"' EXIT
(cd "$W" && unzip -q -o "$APK" 'classes*.dex') || { echo "could not open $APK"; exit 2; }
for f in "$W"/classes*.dex; do
  "$DD" "$f" 2>/dev/null | awk '/Class descriptor/{cls=$4} /      name          :/{m=$3} /      registers     :/{ if (cls ~ /Lai\/bench\//) print $3, cls, m }'
done | sort -rn > "$W/regs"
TOP=$(head -1 "$W/regs")
[ -n "$TOP" ] || { echo "no Bench methods found in the APK"; exit 2; }
OVER=$(awk -v l="$LIMIT" '$1 >= l' "$W/regs")
if [ -n "$OVER" ]; then
  echo "methods at or over $LIMIT registers (split them: move state into an object, handlers into their own function):"
  echo "$OVER" | sed -e 's/^/  /'
  exit 1
fi
echo "highest: $TOP (limit $LIMIT)"
