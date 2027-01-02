#!/bin/sh
# For installed packages whose prerm stops and disables the service on
# upgrade. dpkg runs that script before any script from the new package.
set -eu

if [ "$#" -ne 1 ] || [ ! -f "$1" ]; then
	echo "usage: sudo $0 path/to/loft-node_VERSION_ARCH.deb" >&2
	exit 2
fi
case "$1" in
	/*) package=$1 ;;
	*) package=$PWD/$1 ;;
esac
if [ "$(dpkg-deb -f "$package" Package)" != loft-node ] ||
   [ "$(dpkg-deb -f "$package" Architecture)" != "$(dpkg --print-architecture)" ]; then
	echo "Expected a loft-node package for this machine." >&2
	exit 2
fi

unit=loft-node.service
enabled=$(systemctl is-enabled "$unit" 2>/dev/null || true)
running=0
if systemctl is-active --quiet "$unit"; then running=1; fi

apt-get --no-remove install "$package"

case "$enabled" in
	enabled) systemctl enable "$unit" ;;
	enabled-runtime) systemctl enable --runtime "$unit" ;;
esac
if [ "$running" = 1 ]; then
	systemctl start "$unit"
fi
