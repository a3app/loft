#!/bin/bash
set -eu
out=$1
src=$(cd ../../macOS/gooverlay && pwd)
root=$(go env GOROOT)/src/crypto/x509
# Use Loft's High Sierra Security.framework bindings. Go 1.27 moved
# loadSystemRoots into root.go and expects two platform path lists.
if grep -q '^func loadSystemRoots(' "$root/root.go"; then
    sed '/^\/\/ loadSystemRoots/,$d' "$src/root_darwin.go" > "$out/roots.go"
    echo 'var certFiles, certDirectories []string' >> "$out/roots.go"
else
    cp "$src/root_darwin.go" "$out/roots.go"
fi
cat > "$out/helper-overlay.json" <<JSON
{"Replace":{
"$root/root_darwin.go":"$out/roots.go",
"$root/internal/macos/security.go":"$src/security.go",
"$root/internal/macos/security.s":"$src/security.s"}}
JSON
for arch in amd64 arm64; do
    CGO_ENABLED=0 GOARCH=$arch GOOS=darwin go build -buildvcs=false -trimpath -overlay "$out/helper-overlay.json" -ldflags="-s -w" -o "$out/setup-$arch" ./installer
    if nm -u "$out/setup-$arch" | grep -E 'SecTrustCopyCertificateChain|SecTrustEvaluateWithError'; then exit 1; fi
done
lipo -create "$out/setup-amd64" "$out/setup-arm64" -output "$out/Loft Keenetic.app/Contents/MacOS/Setup"
codesign --force --sign - "$out/Loft Keenetic.app/Contents/MacOS/Setup"
