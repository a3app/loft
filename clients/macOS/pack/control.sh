#!/bin/sh
set -eu
app=$1
arch=$2
host=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Contents/Info.plist")
version=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' "$app/Contents/Info.plist")
ext="$app/Contents/PlugIns/LoftControl.appex/Contents"
mkdir -p "$ext/MacOS"
sed -e "s/__HOST__/$host/g" -e "s/__VERSION__/$version/g" Control/Info.plist > "$ext/Info.plist"
xcrun swiftc -swift-version 5 -parse-as-library -application-extension -Xlinker -e -Xlinker _NSExtensionMain -O \
    -target "$arch-apple-macosx26.0" -sdk "$(xcrun --show-sdk-path)" \
    Sources/App/LoftSnapshot.swift Control/*.swift -o "$ext/MacOS/LoftControl"
