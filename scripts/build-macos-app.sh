#!/bin/sh
# Builds the native macOS menu bar app at dist/Skrin.app, for Apple Silicon and Intel.
# Must be run on macOS 13+ with Xcode Command Line Tools and Go installed.
#
#   scripts/build-macos-app.sh [version]
#
# SKRIN_SIGN_IDENTITY  SHA-1 of the signing certificate. Unset signs ad hoc, for use on this Mac.
# SKRIN_FEED_URL       Where the app looks for updates. Unset builds an app that never updates itself.
set -eu

if [ "$(uname -s)" != "Darwin" ]; then
    echo "build-macos-app.sh must be run on macOS (Darwin)." >&2
    exit 1
fi

syncthing_version="2.2.0"
syncthing_sha256="1bba6d628e0a5598aa24422ab9ccd0045f2bbfdd136468995991848085e3ea08"

version="${1:-0.0.0}"
identity="${SKRIN_SIGN_IDENTITY:--}"
feed="${SKRIN_FEED_URL:-}"
root="$(cd "$(dirname "$0")/.." && pwd)"
app="$root/dist/Skrin.app"
binaries="$app/Contents/MacOS"
frameworks="$app/Contents/Frameworks"
bundle_id="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$root/macos/Info.plist")"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

rm -rf "$app"
mkdir -p "$binaries" "$frameworks" "$app/Contents/Resources"

echo "Building skrin-agent..."
for goarch in arm64 amd64; do
    (cd "$root" && CGO_ENABLED=0 GOOS=darwin GOARCH="$goarch" go build -trimpath \
        -ldflags="-s -w -X main.Version=$version" -o "$work/skrin-agent-$goarch" ./cmd/agent)
done
lipo -create "$work/skrin-agent-arm64" "$work/skrin-agent-amd64" -output "$binaries/skrin-agent"

# One architecture at a time, because building both at once needs the full Xcode.
echo "Building SkrinMenuBar..."
for arch in arm64 x86_64; do
    (cd "$root/macos" && swift build -c release --arch "$arch")
    built="$(cd "$root/macos" && swift build -c release --arch "$arch" --show-bin-path)"
    cp "$built/SkrinMenuBar" "$work/SkrinMenuBar-$arch"
done
lipo -create "$work/SkrinMenuBar-arm64" "$work/SkrinMenuBar-x86_64" -output "$binaries/SkrinMenuBar"

echo "Adding Syncthing $syncthing_version..."
syncthing="syncthing-macos-universal-v$syncthing_version"
curl -fsSL "https://github.com/syncthing/syncthing/releases/download/v$syncthing_version/$syncthing.zip" -o "$work/syncthing.zip"
echo "$syncthing_sha256  $work/syncthing.zip" | shasum -a 256 -c - >/dev/null
ditto -x -k "$work/syncthing.zip" "$work"
cp "$work/$syncthing/syncthing" "$binaries/syncthing"

echo "Adding Sparkle..."
sparkle="$frameworks/Sparkle.framework"
ditto "$root/macos/.build/artifacts/sparkle/Sparkle/Sparkle.xcframework/macos-arm64_x86_64/Sparkle.framework" "$sparkle"
# Only sandboxed apps use these.
rm -rf "$sparkle/XPCServices" "$sparkle/Versions/B/XPCServices"

cp "$root/macos/AppIcon.icns" "$app/Contents/Resources/AppIcon.icns"

plist="$app/Contents/Info.plist"
cp "$root/macos/Info.plist" "$plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $version" -c "Set :CFBundleVersion $version" "$plist"
if [ -n "$feed" ]; then
    /usr/libexec/PlistBuddy -c "Add :SUFeedURL string $feed" "$plist"
fi

# From the inside out. No hardened runtime: it would refuse to load Sparkle without an Apple certificate.
sign() {
    codesign --force --timestamp=none --sign "$identity" "$@"
}
chmod +x "$binaries"/*
sign "$sparkle/Versions/B/Autoupdate"
sign "$sparkle/Versions/B/Updater.app"
sign "$sparkle"
sign --identifier "$bundle_id.syncthing" "$binaries/syncthing"
sign --identifier "$bundle_id.agent" "$binaries/skrin-agent"
sign "$app"

codesign --verify --deep --strict --all-architectures "$app"
for binary in "$binaries"/*; do
    lipo "$binary" -verify_arch arm64 x86_64
done

# macOS ties folder access to this requirement. If it changed between releases, every Mac would ask again.
if [ "$identity" != "-" ]; then
    requirement="$(codesign -d -r- "$app" 2>&1 | sed -n 's/^.*designated => //p')"
    hash="$(echo "$identity" | tr '[:upper:]' '[:lower:]')"
    case "$requirement" in
        "identifier \"$bundle_id\" and certificate root = H\"$hash\"" | \
        "identifier \"$bundle_id\" and certificate leaf = H\"$hash\"") ;;
        *)
            echo "Unexpected signing requirement: $requirement" >&2
            exit 1
            ;;
    esac
fi

echo "Built $app ($version)"
