#!/bin/sh
# Build a UDZO disk image: Loft.app, Applications symlink, README.txt.
# Volume layout (Finder): app left, Applications right — drag to install.
# Run after `make app` (the Makefile's dmg target calls it). Signs the app via
# sign.sh, builds a writable image, lets Finder lay out the window, then
# compresses it to a read-only UDZO image. With a Developer ID it also signs
# the .dmg and, when NOTARY_PROFILE names a stored notarytool profile,
# notarizes and staples it. Output: dist/clients/macOS/loft-macos-VER-{arm64,amd64}.dmg.
# ARCH (arm64 or x86_64) is the slice; Dist arch tokens match Go/ISA.
set -eu

PACK=$(cd "$(dirname "$0")" && pwd)
MACOS=$(cd "$PACK/.." && pwd)
ROOT=$(cd "$MACOS/../.." && pwd)
OUTDIR="$ROOT/dist/clients/macOS"
if [ "${LOFT_CONTROL:-0}" = 1 ]; then OUTDIR="$OUTDIR/control"; fi
APP="$OUTDIR/Loft.app"
VER=$(tr -d ' \n' < "$MACOS/VERSION")
ARCH=${ARCH:-$(uname -m)}
case "$ARCH" in
arm64) TAG=arm64 ;;
x86_64) TAG=amd64 ;;
*)
	echo "dmg: ARCH must be arm64 or x86_64 (got $ARCH)" >&2
	exit 1
	;;
esac
# Local DMGs keep volume name "loft". Dist macos-dmgs builds arm64 then amd64
# on one runner; unique CI names so leftover /Volumes/loft cannot EBUSY the
# next slice (hdiutil 16).
VOL=loft
if [ "${CI:-}" = "true" ]; then
	VOL=loft-$TAG
fi
DMG="$OUTDIR/loft-macos-${VER}-${TAG}.dmg"
RW="$OUTDIR/loft-macos-${VER}-${TAG}.rw.dmg"

# hdiutil 16 = EBUSY (mds, diskimages-helper, leftover attach).
# No-op if the path is already gone, so leftover cleanup does not sleep.
detach_vol() {
	_m=$1
	[ -z "$_m" ] && return 0
	if [ ! -e "$_m" ]; then
		return 0
	fi
	i=0
	while [ "$i" -lt 8 ]; do
		if hdiutil detach "$_m" >/dev/null 2>&1; then
			return 0
		fi
		sleep 1
		i=$((i + 1))
	done
	hdiutil detach "$_m" -force
}

# shellcheck disable=SC1091
. "$PACK/identity.sh"

if [ ! -d "$APP/Contents/MacOS" ]; then
	echo "dmg: build the app first (make app)" >&2
	exit 1
fi

"$PACK/sign.sh" "$APP"

# 1. Stage the volume contents in a temp dir.
STAGE=$(mktemp -d "${TMPDIR:-/tmp}/loft-dmg.XXXXXX")
# cleanup: on any exit, unmount a still-attached image and delete the stage
# dir and the writable intermediate image.
cleanup() {
	if [ -n "${DEV:-}" ]; then
		detach_vol "$DEV" || true
	fi
	if [ -n "${MOUNT:-}" ]; then
		detach_vol "$MOUNT" || true
	fi
	rm -rf "$STAGE"
	rm -f "$RW"
}
trap cleanup EXIT

ditto "$APP" "$STAGE/Loft.app"
sf=$(xcrun --find SetFile 2>/dev/null) || true
if [ -z "$sf" ]; then
	echo "dmg: SetFile not found" >&2
	exit 1
fi
"$sf" -a B "$STAGE/Loft.app"
ln -s /Applications "$STAGE/Applications"
cp "$PACK/README.txt" "$STAGE/README.txt"
if [ -f "$MACOS/Resources/loft.icns" ]; then
	cp "$MACOS/Resources/loft.icns" "$STAGE/.VolumeIcon.icns"
fi

# 2. Build a writable image and mount it so the window layout can be set.
rm -f "$DMG" "$RW"
hdiutil create -ov -volname "$VOL" -fs HFS+ -srcfolder "$STAGE" -format UDRW "$RW" >/dev/null

detach_vol "/Volumes/$VOL" || true
detach_vol "/Volumes/loft" || true
# CI has no Finder session; osascript would hang the runner.
if [ "${CI:-}" = "true" ]; then
	ATTACH=$(hdiutil attach -readwrite -noverify -noautoopen -nobrowse "$RW")
else
	ATTACH=$(hdiutil attach -readwrite -noverify -noautoopen "$RW")
fi
DEV=$(printf '%s\n' "$ATTACH" | awk '/\/Volumes\// {print $1; exit}')
MOUNT=$(printf '%s\n' "$ATTACH" | grep -o '/Volumes/.*' | tail -1)
if [ -z "$MOUNT" ] || [ ! -d "$MOUNT" ]; then
	echo "dmg: failed to mount $RW" >&2
	exit 1
fi

if [ -f "$MOUNT/.VolumeIcon.icns" ]; then
	"$sf" -a C "$MOUNT" 2>/dev/null || true
fi
"$sf" -a B "$MOUNT/Loft.app"
# Hide README from the icon grid if Finder layout runs; keep the file visible.
# Users still see README.txt in the window.

# 3. Ask Finder to arrange icons; the layout is saved in the volume's
#    .DS_Store. Best effort: a failure only means a plainer window.
if [ "${CI:-}" != "true" ] && command -v osascript >/dev/null 2>&1; then
	osascript <<EOF || true
tell application "Finder"
	tell disk "$VOL"
		open
		set current view of container window to icon view
		set toolbar visible of container window to false
		set statusbar visible of container window to false
		set bounds of container window to {280, 160, 920, 560}
		set theView to icon view options of container window
		set arrangement of theView to not arranged
		set icon size of theView to 96
		set text size of theView to 12
		delay 0.4
		set position of item "Loft.app" of container window to {160, 180}
		set position of item "Applications" of container window to {480, 180}
		set position of item "README.txt" of container window to {320, 340}
		close
		open
		update without registering applications
		delay 1
		close
	end tell
end tell
EOF
fi

# 4. Unmount and convert to the compressed read-only image that ships.
sync
if [ -n "${DEV:-}" ]; then
	detach_vol "$DEV" || detach_vol "$MOUNT"
else
	detach_vol "$MOUNT"
fi
MOUNT=""
DEV=""
hdiutil convert "$RW" -format UDZO -imagekey zlib-level=9 -o "$DMG" >/dev/null
rm -f "$RW"

# 5. Sign (and optionally notarize) the image itself.
if [ "$CODESIGN_ID" != "-" ]; then
	codesign --force --sign "$CODESIGN_ID" --timestamp "$DMG"
	echo "dmg: signed $DMG"
	if [ -n "${NOTARY_PROFILE:-}" ]; then
		xcrun notarytool submit "$DMG" --keychain-profile "$NOTARY_PROFILE" --wait
		xcrun stapler staple "$DMG"
		echo "dmg: notarized $DMG"
	fi
fi

echo "dmg: $DMG"
