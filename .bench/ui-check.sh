#!/bin/sh
# The UI gate (docs/UI-RULES.md section 5): 0 all passed, 1 a defect it names, 2 a check could not run.
#
#   sh .bench/ui-check.sh
#
# 1. ui-lint       R1 words, R2 raw fields, R11 raw values in the Lab screens (always)
# 2. android specs the *Spec* unit tests of the Android client (set UI_SKIP_ANDROID=1 to skip)
# 2b. android-dex no Bench method near the verifier's 256-register limit (builds the APK)
# 3. mac specs     parses an xcodebuild log when UI_MAC_RESULT names one ("Executed N tests, with M failures")
# 4. layout        ui-layout on every *.json layout and *.xml uiautomator dump in $UI_LAYOUT_DIR
# A check with nothing to look at (no UI_MAC_RESULT, no UI_LAYOUT_DIR) is reported as skipped,
# not as passed. A defect (1) outranks a check that could not run (2).
ROOT=$(cd "$(dirname "$0")/.." && pwd) || exit 2
cd "$ROOT" || exit 2
BENCH=$ROOT/.bench
WORK=$(mktemp -d "${TMPDIR:-/tmp}/ui-check.XXXXXX") || exit 2
trap 'rm -rf "$WORK"' EXIT
trap 'exit 2' INT TERM
DEFECT=0
BLIND=0
SUMMARY=

record() { # name status detail
  SUMMARY="$SUMMARY
$(printf '%-14s %-8s %s' "$1" "$2" "$3")"
  case $2 in defect) DEFECT=1 ;; blind) BLIND=1 ;; esac
}
show() { sed -e 's/^/    /' "$1" | head -${2:-30}; }

# 1. ui-lint
node "$BENCH/ui-lint.mjs" >"$WORK/lint.out" 2>&1
case $? in
  0) record ui-lint passed "$(tail -1 "$WORK/lint.out")" ;;
  1) record ui-lint defect "$(tail -1 "$WORK/lint.out")"; show "$WORK/lint.out" 40 ;;
  *) record ui-lint blind "could not run"; show "$WORK/lint.out" ;;
esac

# 2. Android spec tests
if [ -n "$UI_SKIP_ANDROID" ]; then
  record android-specs skipped "UI_SKIP_ANDROID is set"
elif [ ! -x "$ROOT/apps/android/gradlew" ]; then
  record android-specs blind "apps/android/gradlew not found"
else
  (cd "$ROOT/apps/android" && JAVA_HOME=${JAVA_HOME_ANDROID:-/home/dev/.toolchain/jdk-17.0.21.1+2} ./gradlew testDebugUnitTest --tests '*Spec*' --offline -q) >"$WORK/android.out" 2>&1
  rc=$?
  if [ $rc -eq 0 ]; then
    record android-specs passed "testDebugUnitTest --tests '*Spec*'"
  elif grep -Eq 'tests completed|There were failing tests|Test.* FAILED|FAILED$' "$WORK/android.out"; then
    record android-specs defect "spec tests failed"; grep -E 'FAILED|AssertionError|tests completed|Exception' "$WORK/android.out" | head -30 | sed -e 's/^/    /'
  else
    record android-specs blind "gradle could not run the spec tests (no *Spec* tests, or the build failed)"; tail -15 "$WORK/android.out" | sed -e 's/^/    /'
  fi
fi

# 2b. Android bytecode: a method at the register limit crashes on the device, not in unit tests.
if [ -z "$UI_SKIP_ANDROID" ] && [ -x "$ROOT/apps/android/gradlew" ]; then
  sh "$BENCH/android-dex.sh" >"$WORK/dex.out" 2>&1
  case $? in
    0) record android-dex passed "$(tail -1 "$WORK/dex.out")" ;;
    1) record android-dex defect "a method is at the register limit"; show "$WORK/dex.out" 20 ;;
    *) record android-dex blind "$(tail -1 "$WORK/dex.out")" ;;
  esac
fi

# 3. macOS spec tests
if [ -z "$UI_MAC_RESULT" ]; then
  record mac-specs skipped "UI_MAC_RESULT not set"
elif [ ! -r "$UI_MAC_RESULT" ]; then
  record mac-specs blind "cannot read $UI_MAC_RESULT"
else
  # xcodebuild prints one line per suite; the whole run is the one with the most tests.
  LINE=$(grep -E 'Executed [0-9]+ tests?, with' "$UI_MAC_RESULT" | sed 's/, with [0-9]* tests\{0,1\} skipped and/, with/' | awk '{for(i=1;i<=NF;i++) if($i=="Executed") print $(i+1), $0}' | sort -n | tail -1 | cut -d' ' -f2-)
  N=$(printf '%s\n' "$LINE" | sed -n 's/.*Executed \([0-9][0-9]*\) tests\{0,1\}, with \([0-9][0-9]*\) failures\{0,1\}.*/\1/p')
  M=$(printf '%s\n' "$LINE" | sed -n 's/.*Executed \([0-9][0-9]*\) tests\{0,1\}, with \([0-9][0-9]*\) failures\{0,1\}.*/\2/p')
  if [ -z "$N" ]; then record mac-specs blind "no 'Executed N tests' line in $UI_MAC_RESULT"
  elif [ "$N" -eq 0 ]; then record mac-specs blind "0 tests executed"
  elif [ "$M" -gt 0 ]; then record mac-specs defect "$M of $N tests failed"; grep -E "error:|failed" "$UI_MAC_RESULT" | head -20 | sed -e 's/^/    /'
  else record mac-specs passed "$N tests, 0 failures"; fi
fi

# 4. rendered layout
if [ -z "$UI_LAYOUT_DIR" ]; then
  record layout skipped "UI_LAYOUT_DIR not set"
else
  node "$BENCH/ui-layout.mjs" "$UI_LAYOUT_DIR" >"$WORK/layout.out" 2>&1
  case $? in
    0) record layout passed "$(tail -1 "$WORK/layout.out")" ;;
    1) record layout defect "$(tail -1 "$WORK/layout.out")"; show "$WORK/layout.out" 40 ;;
    *) record layout blind "could not look"; show "$WORK/layout.out" ;;
  esac
fi

printf '%s\n' "ui-check:$SUMMARY"
[ $DEFECT -eq 1 ] && exit 1
[ $BLIND -eq 1 ] && exit 2
exit 0
