#include "update.h"
#include <stdio.h>
#include <string.h>

/* Accept release versions only. No aliases, suffixes or integer wraparound. */
static int parse(const char *v, unsigned parts[3]) {
    for (int i = 0; i < 3; i++) {
        unsigned n = 0;
        if (*v < '0' || *v > '9' || (*v == '0' && v[1] >= '0' && v[1] <= '9')) return 0;
        do {
            n = n * 10 + (unsigned)(*v++ - '0');
            if (n > 65535) return 0;
        } while (*v >= '0' && *v <= '9');
        parts[i] = n;
        if (i < 2 && *v++ != '.') return 0;
    }
    return !*v;
}

int update_manifest(const char *sums, unsigned size, const char *version,
                    const char *current, const char *arch, const char *hex) {
    unsigned v[3], local[3];
    int newer = 0, found = 0;
    char expected[96];
    if (!size || size > UPDATE_MAX_SUMS || !parse(version, v) || !parse(current, local)) return 0;
    for (int i = 0; i < 3; i++) {
        if (v[i] == local[i]) continue;
        newer = v[i] > local[i];
        break;
    }
    int n = snprintf(expected, sizeof expected, "loft-windows-%s-%s.zip", version, arch);
    if (!newer || n <= 0 || (size_t)n >= sizeof expected || memchr(sums, 0, size)) return 0;
    const char *end = sums + size;
    while (sums < end) {
        const char *eol = memchr(sums, '\n', (size_t)(end - sums));
        if (!eol || eol - sums <= 66 || sums[64] != ' ' || sums[65] != ' ') return 0;
        if (eol - sums == 66 + n && !memcmp(sums + 66, expected, (size_t)n)) {
            if (found || memcmp(sums, hex, 64)) return 0;
            found = 1;
        }
        sums = eol + 1;
    }
    return found;
}
