#ifndef LOFT_UPDATE_H
#define LOFT_UPDATE_H

#define UPDATE_MAX_ZIP (32u * 1024u * 1024u)
#define UPDATE_MAX_SUMS 2048
#define UPDATE_SIGNATURE 384
#define UPDATE_COMMAND "update-v1"
#define UPDATE_CHUNK 32768
#define UPDATE_VERSION 32

#if defined(_M_ARM64) || defined(__aarch64__)
#define UPDATE_ARCH "arm64"
#elif defined(_WIN64)
#define UPDATE_ARCH "amd64"
#else
#define UPDATE_ARCH "386"
#endif

/* Validate the exact platform, version and digest in an authenticated list. */
int update_manifest(const char *sums, unsigned size, const char *version,
                    const char *current, const char *arch, const char *hex);

#ifdef _WIN32
#include <windows.h>
#include "install.h"

typedef struct {
    DWORD zip_size, sums_size;
    char version[UPDATE_VERSION];
    BYTE signature[UPDATE_SIGNATURE];
} UpdateHeader;

enum {
    UPDATE_SEND = 0x80, UPDATE_ACCEPTED, UPDATE_INVALID, UPDATE_UNAVAILABLE
};
int update_read(HANDLE pipe, void *data, DWORD size, DWORD deadline);
int update_write(HANDLE pipe, const void *data, DWORD size);
int update_send(HANDLE pipe, BYTE code);
int update_spawn(HANDLE pipe, const wchar_t *src, const wchar_t *mode,
                 DWORD pid, const wchar_t *dir, HANDLE *child);
int update_verify(const UpdateHeader *hdr, const char *sums, const BYTE *zip);
int update_extract(const BYTE *buf, DWORD size, const wchar_t *dest);
int update_write_file(const wchar_t *path, const BYTE *bytes, DWORD size);
int update_accept(HANDLE pipe);
int service_protected(const wchar_t *dir);
int legacy_service(wchar_t *dir);
int portable_root(wchar_t *root);
int portable_create(const wchar_t *root, const wchar_t *dir);
int portable_remove(const wchar_t *root, const wchar_t *dir);
int portable_target(const wchar_t *dir, wchar_t *service);
DWORD update_service_pid(const wchar_t *dir, int try_start);
const char *update_submit(const wchar_t *dir, const wchar_t *work, const char *version, int *invalid);
int update_observe(HANDLE pipe, DWORD pid, const wchar_t *dir, int split);
int update_replace(HANDLE pipe, DWORD service_pid, const wchar_t *dir);
#endif
#endif
