#include "update.h"
#include <assert.h>
#include <stdio.h>
#include <string.h>

#define HEX "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
#define LINE HEX "  loft-windows-1.10.0-amd64.zip\n"
#define PORTABLE HEX "  loft-windows-1.10.0-amd64-portable.zip\n"
#define MANIFEST LINE HEX "  loft-windows-1.10.0-386.zip\n" HEX "  loft-windows-1.10.0-arm64.zip\n"
#define CHECK(s, v, local, arch) update_manifest(s, sizeof(s)-1, v, local, arch, HEX)

int main(void) {
    assert(!CHECK(PORTABLE, "1.10.0", "1.0.50", "amd64"));
    assert(CHECK(PORTABLE MANIFEST, "1.10.0", "1.0.50", "amd64"));
    assert(CHECK(MANIFEST, "1.10.0", "1.9.9", "amd64"));
    assert(CHECK(MANIFEST, "1.10.0", "1.0.49", "386"));
    assert(CHECK(MANIFEST, "1.10.0", "0.99.99", "arm64"));
    assert(!CHECK(LINE, "1.10.0", "1.9.9", "arm64"));
    assert(!CHECK(LINE, "1.10.0", "1.10.0", "amd64"));
    assert(!CHECK(LINE, "1.10.0", "1.10.1", "amd64"));
    assert(!CHECK(LINE, "1.11.0", "1.9.9", "amd64"));
    assert(!CHECK(LINE, "1.10.0", "1.9", "amd64"));
    assert(!CHECK(LINE LINE, "1.10.0", "1.9.9", "amd64"));
    assert(!CHECK(LINE "\0", "1.10.0", "1.9.9", "amd64"));
    assert(!CHECK(HEX "  ./loft-windows-1.10.0-amd64.zip\n", "1.10.0", "1.9.9", "amd64"));
    assert(!CHECK(HEX "  loft-windows-1.10.0-amd64.zip.sig\n", "1.10.0", "1.9.9", "amd64"));
    assert(!CHECK(HEX "  loft-windows-01.10.0-amd64.zip\n", "01.10.0", "1.9.9", "amd64"));
    assert(!CHECK(HEX "  loft-windows-1.10.0-beta-amd64.zip\n", "1.10.0-beta", "1.9.9", "amd64"));
    assert(!CHECK(HEX "  loft-windows-65536.0.0-amd64.zip\n", "65536.0.0", "1.9.9", "amd64"));
    char changed[] = MANIFEST;
    changed[0] = 'f';
    assert(!CHECK(changed, "1.10.0", "1.9.9", "amd64"));
    assert(!update_manifest(LINE, sizeof LINE - 2, "1.10.0", "1.9.9", "amd64", HEX));
    puts("update: exact hash, architecture, strict newer version and manifest format OK");
}
