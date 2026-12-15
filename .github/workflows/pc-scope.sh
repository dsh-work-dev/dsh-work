#!/usr/bin/env bash
# Read the NUL-delimited paths from git diff --no-renames so moves out of
# a subsystem still test it. A missing base must never turn into a docs run.
set -euo pipefail
code=false
computer=false
cef=false
full=false
case "$1" in
  full) code=true; full=true ;;
  quick) code=true ;;
  changes|main)
    while IFS= read -r -d '' file; do
      case "$file" in
        docs/*|README*.md|CONTRIBUTING*.md|COMMERCIAL*.md|AGENTS.md|.agents/skills/*.md) continue ;;
      esac
      code=true
      case "$file" in
        internal/animator/*|native/animator/*|internal/computerpreview/*|internal/automation/computer*|\
        internal/automation/testdata/*|internal/automation/auv*|internal/automation/assets/computer-*|\
        internal/automation/bridge.go|internal/automation/visual.go|internal/automation/service.go|\
        internal/desktopapp/computer*|internal/desktopapp/testdata/*|internal/nativeui/computer*|\
        internal/hostplugins/automation/*|internal/app/*automation*|internal/settings/computer*|\
        frontend/*computer*|frontend/*Computer*|frontend/vite.config.*|frontend/package*.json|\
        scripts/*computer-views*|scripts/build-animator.mjs|scripts/dev-cdp.mjs|tools/dsh/*|\
        .github/actions/verify-computer-package/*|.github/workflows/pc*|go.mod|go.sum)
          computer=true ;;
      esac
      # macOS and Linux sources cannot affect the Windows broker.
      case "$file" in
        native/embeddedbrowser/mac/*|native/embeddedbrowser/linux/*|internal/embeddedbrowser/macowner/*|*_darwin.*|*_darwin_test.go|*_linux.*|*_linux_test.go) ;;
        native/embeddedbrowser/*|internal/embeddedbrowser/*|internal/browserhost/*|\
        internal/desktopapp/embedded*|internal/desktopapp/browser*|internal/desktopclient/embedded*|\
        internal/desktopbridge/embedded*|internal/desktopbridge/assets*|internal/automation/browser*|internal/automation/assets/browser/*|\
        internal/platform/cef*|frontend/src/embedded-browser*|scripts/*windows*cef*|\
        scripts/build-windows.ps1|tools/dsh/*)
          cef=true ;;
      esac
    done
    if [[ "$1" == main && "$code" == true ]]; then full=true; fi ;;
  *) echo "Unknown PC check profile: $1" >&2; exit 1 ;;
esac
if [[ "$full" == true ]]; then computer=true; cef=true; fi
printf 'code=%s\ncomputer=%s\ncef=%s\nfull=%s\n' "$code" "$computer" "$cef" "$full"
