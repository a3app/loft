/* Strict reader shared by the portable updater and the service. */
#define WIN32_LEAN_AND_MEAN
#include "update.h"
#include "puff.h"
#include <stdlib.h>
#include <string.h>

/* Lookup table for CRC-32 (the checksum zip stores per file), built once on
   first use. */
static unsigned long crc_table[256];
static int crc_ready;

/* crc_init fills crc_table for the standard zip CRC-32 polynomial. */
static void crc_init(void) {
    unsigned long n, c;
    int k;
    if (crc_ready) return;
    for (n = 0; n < 256; n++) {
        c = n;
        for (k = 0; k < 8; k++) c = (c & 1) ? (0xedb88320ul ^ (c >> 1)) : (c >> 1);
        crc_table[n] = c;
    }
    crc_ready = 1;
}

/* crc32_bytes computes the zip CRC-32 of a buffer. */
static unsigned long crc32_bytes(const unsigned char *p, unsigned long n) {
    unsigned long c = 0xfffffffful;
    crc_init();
    while (n--) c = crc_table[(c ^ *p++) & 0xff] ^ (c >> 8);
    return c ^ 0xfffffffful;
}

/* ru16 and ru32 read little-endian integers from zip headers. */
static unsigned short ru16(const unsigned char *p) {
    return (unsigned short)(p[0] | (p[1] << 8));
}

static unsigned long ru32(const unsigned char *p) {
    return (unsigned long)p[0] | ((unsigned long)p[1] << 8) | ((unsigned long)p[2] << 16) | ((unsigned long)p[3] << 24);
}

/* name_ok accepts only safe relative paths from inside the zip: no drive
   letter, no leading slash or dot, no "." or ".." folder parts and no final
   "..", no backslash,
   and only letters, digits, '_', '-', '.' and '/'. This stops an archive
   from writing outside the staging folder. */
static int name_ok(const char *name) {
    const char *p;
    int dot = 0;
    if (!name || !name[0] || name[0] == '/' || name[0] == '\\') return 0;
    if ((name[0] >= 'A' && name[0] <= 'Z' && name[1] == ':') || name[0] == '.') return 0;
    for (p = name; *p; p++) {
        unsigned char c = (unsigned char)*p;
        if (c == '\\' || c < 0x20 || c == ':' || c == '*' || c == '?' || c == '"' || c == '<' || c == '>' || c == '|') return 0;
        if (c == '/') {
            if (dot == 1 || dot == 2) return 0;
            dot = 0;
            continue;
        }
        if (c == '.') {
            dot++;
            continue;
        }
        dot = 0;
        if (!((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-')) return 0;
    }
    return dot != 2;
}

/* mkdir_one creates one folder; an existing folder counts as success. */
static int mkdir_one(const wchar_t *path) {
    if (CreateDirectoryW(path, NULL)) return 1;
    return GetLastError() == ERROR_ALREADY_EXISTS;
}

/* ensure_parent creates every missing folder above path, one level at a
   time (like "mkdir -p" on the parent). */
static int ensure_parent(const wchar_t *path) {
    wchar_t buf[MAX_PATH];
    wchar_t *s;
    size_t n = wcslen(path);
    if (n == 0 || n >= MAX_PATH) return 0;
    memcpy(buf, path, (n + 1) * sizeof(wchar_t));
    s = wcsrchr(buf, L'\\');
    if (!s) return 1;
    *s = 0;
    for (s = buf; *s; s++) {
        if (*s != L'\\') continue;
        if (s == buf) continue;
        if (s == buf + 2 && buf[1] == L':') continue;
        *s = 0;
        if (!mkdir_one(buf)) return 0;
        *s = L'\\';
    }
    return mkdir_one(buf);
}

/* write_bytes writes a buffer to a new file, creating parent folders.
   A failed write deletes the partial file. */
int update_write_file(const wchar_t *path, const unsigned char *data, unsigned long n) {
    HANDLE h;
    DWORD wr = 0, off = 0;
    if (!ensure_parent(path)) return 0;
    h = CreateFileW(path, GENERIC_WRITE, 0, NULL, CREATE_NEW, FILE_ATTRIBUTE_NORMAL, NULL);
    if (h == INVALID_HANDLE_VALUE) return 0;
    while (off < n) {
        DWORD chunk = n - off > 1u << 20 ? 1u << 20 : (DWORD)(n - off);
        if (!WriteFile(h, data + off, chunk, &wr, NULL) || wr == 0) {
            CloseHandle(h);
            DeleteFileW(path);
            return 0;
        }
        off += wr;
    }
    CloseHandle(h);
    return 1;
}

/* to_wide checks a zip entry name with name_ok and converts it to a UTF-16
   Windows relative path with backslashes. Invalid UTF-8 is rejected. */
static int to_wide(const char *name, wchar_t *dst, int n) {
    wchar_t *w;
    int k;
    if (name[0] == '.' && name[1] == '/') name += 2;
    if (!name_ok(name)) return 0;
    k = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, name, -1, dst, n);
    if (k <= 0) return 0;
    for (w = dst; *w; w++)
        if (*w == L'/') *w = L'\\';
    return 1;
}

/* Extract exactly the bytes already checked by the caller. */
int update_extract(const BYTE *buf, DWORD sz, const wchar_t *dest) {
    const unsigned char *eocd, *cd, *end;
    unsigned long n, off, count, i;
    int ok = 0;
    if (sz < 22 || sz > UPDATE_MAX_ZIP) return 0;
    /* 1. Find the end-of-central-directory record by scanning back from the end
          (it sits within the last 64 KB plus 22 bytes, after an optional comment). */
    n = sz;
    eocd = NULL;
    off = n - 22;
    for (;;) {
        if (buf[off] == 0x50 && buf[off + 1] == 0x4b && buf[off + 2] == 0x05 && buf[off + 3] == 0x06) {
            eocd = buf + off;
            break;
        }
        if (off == 0 || n - off > 65557) break;
        off--;
    }
    if (!eocd) goto done;
    count = ru16(eocd + 10);
    off = ru32(eocd + 16);
    if (count == 0 || count > 256 || off >= n) goto done;
    /* 2. Walk the central directory, one entry per file or folder. */
    cd = buf + off;
    end = eocd;
    for (i = 0; i < count; i++) {
        unsigned short method, flag, nlen, elen, clen;
        unsigned long crc, comp, uncomp, local, dlen, slen;
        const unsigned char *data, *lh;
        char name[260];
        wchar_t rel[260], path[MAX_PATH];
        unsigned char *out = NULL;
        int dir;
        if (cd > end || end - cd < 46 || ru32(cd) != 0x02014b50ul) goto done;
        flag = ru16(cd + 8);
        method = ru16(cd + 10);
        crc = ru32(cd + 16);
        comp = ru32(cd + 20);
        uncomp = ru32(cd + 24);
        nlen = ru16(cd + 28);
        elen = ru16(cd + 30);
        clen = ru16(cd + 32);
        local = ru32(cd + 42);
        if (flag & 1) goto done;
        if (nlen == 0 || nlen >= sizeof name || end - cd < 46 + nlen + elen + clen) goto done;
        if (memchr(cd + 46, 0, nlen)) goto done;
        memcpy(name, cd + 46, nlen);
        name[nlen] = 0;
        cd += 46 + nlen + elen + clen;
        dir = name[nlen - 1] == '/';
        if (name[0] == '.' && name[1] == '/') {
            memmove(name, name + 2, strlen(name + 2) + 1);
        }
        if (!name[0]) continue;
        if (dir && name[strlen(name) - 1] == '/') name[strlen(name) - 1] = 0;
        if (!name_ok(name)) goto done;
        if (!to_wide(name, rel, 260)) goto done;
        if (dir ? (wcscmp(rel, L"bin") && wcscmp(rel, L"lang")) : !layout_allowed(rel, 0)) goto done;
        if (wcslen(dest) + wcslen(rel) + 2 >= MAX_PATH) goto done;
        if (!layout_join(path, dest, rel)) goto done;
        if (dir) {
            if (!ensure_parent(path) || !mkdir_one(path)) goto done;
            continue;
        }
        /* 3. The file data follows its local header; store it or inflate it. */
        if (local > n || n - local < 30 || ru32(buf + local) != 0x04034b50ul) goto done;
        lh = buf + local;
        if (ru16(lh + 6) & 1) goto done;
        unsigned long header = 30u + ru16(lh + 26) + ru16(lh + 28);
        if (header > n - local || comp > n - local - header) goto done;
        data = lh + header;
        if (comp > UPDATE_MAX_ZIP || uncomp > UPDATE_MAX_ZIP) goto done;
        if (method == 0) {
            if (comp != uncomp) goto done;
            if (uncomp && crc32_bytes(data, uncomp) != crc) goto done;
            if (!update_write_file(path, data, uncomp)) goto done;
            continue;
        }
        if (method != 8) goto done;
        out = (unsigned char *)malloc(uncomp ? uncomp : 1);
        if (!out) goto done;
        dlen = uncomp;
        slen = comp;
        if (puff(out, &dlen, data, &slen) != 0 || dlen != uncomp || crc32_bytes(out, uncomp) != crc) {
            free(out);
            goto done;
        }
        if (!update_write_file(path, out, uncomp)) {
            free(out);
            goto done;
        }
        free(out);
    }
    ok = 1;
done:
    return ok;
}
