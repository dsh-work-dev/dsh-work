#!/bin/bash
# Live, PID-targeted background input on Apple Silicon. Use an existing
# publication so macOS permissions stay associated with the same test app.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ "$(uname -sm)" == "Darwin arm64" ]] || { echo "Requires macOS on Apple Silicon" >&2; exit 1; }
# A Full candidate exercises both engines unless one is selected for diagnosis.
dmg=
if [[ "${1:-}" == --dmg && $# -ge 2 ]]; then
  dmg=$(realpath "$2")
  shift 2
fi
if (( $# > 1 )); then
  echo "Usage: $0 [--dmg FILE] [official|auv|both]" >&2
  exit 2
fi
unset DSH_WORK_TEST_DMG_EXECUTABLE
engine=${1:-both}
case "$engine" in
  both) engines=(official auv) ;;
  official|auv) engines=("$engine") ;;
  *) echo "Usage: $0 [--dmg FILE] [official|auv|both]" >&2; exit 2 ;;
esac
if [[ -z "$dmg" && "$engine" != official ]]; then
  if [[ ! -f "${DSH_WORK_CEF_MAC_PUBLICATION:-}" ]]; then
    echo 'Set DSH_WORK_CEF_MAC_PUBLICATION to publication.json from build-embedded-cef-mac.mjs' >&2
    exit 1
  fi
  export DSH_WORK_CEF_MAC_PUBLICATION="$(realpath "$DSH_WORK_CEF_MAC_PUBLICATION")"
fi
pin=$(node -p "require('./tools/dsh/package.json').dependencies['@deepseek-ai/dsh']")
if [[ ! -f tools/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js ||
      ! -f tools/dsh/node_modules/@deepseek-ai/dsh/package.json ||
      $(node -p "require('./tools/dsh/node_modules/@deepseek-ai/dsh/package.json').version") != "$pin" ]]; then
  npm ci --prefix tools/dsh --ignore-scripts --no-audit --no-fund
fi
echo "Computer Agent runtime: DSH $pin"
wails3 task frontend:build
# The instrumented bundle has its own identity and cannot become active.
# Leave only the log. Wails owns the main thread once per native process.
mkdir -p bin
scratch=$(mktemp -d "$PWD/bin/e71.XXXXXXXX")
mount=
cleanup() {
  if [[ -n "$mount" ]]; then
    diskutil eject "$mount" || { echo "Could not detach $mount" >&2; exit 1; }
  fi
  rm -rf "$scratch"
}
trap cleanup EXIT
log="$PWD/bin/computer-views.log"
git rev-parse HEAD | tee "$log"
if [[ -n "$dmg" ]]; then
  shasum -a 256 "$dmg" | tee -a "$log"
  hdiutil verify "$dmg"
  mkdir "$scratch/volume"
  if diskutil image attach -help >/dev/null 2>&1; then
    diskutil image attach --readOnly --nobrowse --mountPoint "$scratch/volume" "$dmg"
  else
    hdiutil attach -readonly -nobrowse -mountpoint "$scratch/volume" "$dmg"
  fi
  mount="$scratch/volume"
  # Launch a copy like an installed app. Keychain services may retain a
  # reference to the broker after it exits and prevent image ejection.
  ditto "$mount/DSH Work.app" "$scratch/DSH Work.app"
  diskutil eject "$mount"
  mount=
  candidate="$scratch/DSH Work.app/Contents"
  codesign --verify --deep --strict "$scratch/DSH Work.app"
  export DSH_WORK_TEST_DMG_EXECUTABLE="$candidate/MacOS/dsh-work"
  "$candidate/MacOS/dsh-work-cli" cef-package-verify
  "$DSH_WORK_TEST_DMG_EXECUTABLE" cef-package-verify
fi
bundle="$scratch/ControlTest.app"
contents="$bundle/Contents"
exe="$contents/MacOS"
assets="$contents/Resources"
mkdir -p "$exe" "$assets"
cp build/darwin/Info.plist "$contents/"
plutil -replace CFBundleIdentifier -string dev.dsh-work.fixture.e71.controls "$contents/Info.plist"
plutil -replace CFBundleName -string "E71 Control Test" "$contents/Info.plist"
plutil -replace CFBundleDisplayName -string "E71 Control Test" "$contents/Info.plist"
plutil -remove CFBundleURLTypes "$contents/Info.plist"
plutil -insert LSBackgroundOnly -bool true "$contents/Info.plist"
ditto frontend/dist "$assets/dist"
cp build/darwin/icons.icns "$assets/"
if [[ -n "$dmg" ]]; then
  cp "$candidate/MacOS/workeripc-mac.node" "$candidate/MacOS/dsh-cua-animator" "$exe/"
  cp "$candidate/Resources/WindowBorder.metal" "$candidate/Resources/dsh-cua-animations.LICENSE" "$assets/"
else
  node scripts/build-workeripc-mac.mjs --output-dir "$scratch"
  cp "$scratch/workeripc-mac.node" "$exe/"
  node scripts/build-animator.mjs --output-dir "$exe"
  mv "$exe/WindowBorder.metal" "$exe/dsh-cua-animations.LICENSE" "$assets/"
fi
MACOSX_DEPLOYMENT_TARGET=15.0 go test -c -tags production,nativefixture -o "$exe/dsh-work" ./internal/desktopapp
codesign -f -s - "$bundle"
codesign --verify --strict --deep "$bundle"

cd internal/desktopapp
export DSH_WORK_LIVE_COMPUTER_VIEWS=1
for native in 0 1; do
  for name in "${engines[@]}"; do
    echo "engine=$name WKWebView=$native" | tee -a "$log"
    runlog="$scratch/$native-$name.log"
    DSH_WORK_TEST_WK_CONTROL="$native" "$exe/dsh-work" -test.v -test.timeout=2m \
      -test.run "^TestMacAgentViews$/${name}$" 2>&1 | tee "$runlog" | tee -a "$log"
    grep -Fq -- "--- PASS: TestMacAgentViews/$name (" "$runlog"
  done
done
