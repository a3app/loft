/* The profile id is local to a Windows account. The account is derived
   from the pipe client's process, never from a field supplied by the GUI. */
#define WIN32_LEAN_AND_MEAN
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <iphlpapi.h>
#include <bcrypt.h>
#include <wchar.h>
#include "adapter.h"

int adapter_identity(HANDLE caller, const TunnelProfile *profile, AdapterIdentity *id) {
    if (!profile->id[0] || !memchr(profile->id, 0, LOFT_ID) || !memchr(profile->name, 0, LOFT_NAME)) return 0;
    for (const char *s = profile->id; *s; s++)
        if (!((*s >= 'a' && *s <= 'z') || (*s >= 'A' && *s <= 'Z') ||
              (*s >= '0' && *s <= '9') || *s == '-' || *s == '_')) return 0;
    HANDLE token;
    DWORD size;
    union { TOKEN_USER user; BYTE buf[sizeof(TOKEN_USER) + SECURITY_MAX_SID_SIZE]; } info;
    if (!OpenProcessToken(caller, TOKEN_QUERY, &token)) return 0;
    int ok = GetTokenInformation(token, TokenUser, &info, sizeof info, &size);
    CloseHandle(token);
    if (!ok) return 0;
    BCRYPT_ALG_HANDLE algorithm = NULL;
    BCRYPT_HASH_HANDLE hash = NULL;
    BYTE digest[32];
    ok = !BCryptOpenAlgorithmProvider(&algorithm, BCRYPT_SHA256_ALGORITHM, NULL, 0) &&
         !BCryptCreateHash(algorithm, &hash, NULL, 0, NULL, 0, 0) &&
         !BCryptHashData(hash, (PUCHAR)"Loft/TUN/1", 10, 0) &&
         !BCryptHashData(hash, info.user.User.Sid, GetLengthSid(info.user.User.Sid), 0) &&
         !BCryptHashData(hash, (PUCHAR)profile->id, (ULONG)strlen(profile->id), 0) &&
         !BCryptFinishHash(hash, digest, sizeof digest, 0);
    if (hash) BCryptDestroyHash(hash);
    if (algorithm) BCryptCloseAlgorithmProvider(algorithm, 0);
    if (!ok) return 0;
    memcpy(&id->guid, digest, sizeof id->guid);
    id->guid.Data3 = (id->guid.Data3 & 0xfff) | 0x8000;
    id->guid.Data4[0] = (id->guid.Data4[0] & 0x3f) | 0x80;
    WCHAR label[LOFT_NAME];
    if (!MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, *profile->name ? profile->name : profile->id,
                             -1, label, ARRAYSIZE(label))) return 0;
    for (int i = 0; label[i]; i++) {
        if (i >= 80) { label[i] = 0; break; }
        if (label[i] < 32 || wcschr(L"\\/:*?\"<>|\r\n", label[i])) label[i] = L'_';
    }
    size_t n = wcslen(label);
    if (n && IS_HIGH_SURROGATE(label[n-1])) label[n-1] = 0;
    return swprintf(id->alias, ARRAYSIZE(id->alias), L"Loft - %ls [%08lx]", label, id->guid.Data1) > 0;
}

/* Use the same name setter as Wintun (api/nci.h). The desktop Network
   Connections COM shell is not always available to a service. Win7 may
   assign a different GUID, so target the LUID of the held adapter. */
int adapter_rename(NET_LUID luid, const WCHAR *alias) {
    typedef DWORD (WINAPI *SetName)(const GUID *, LPCWSTR);
    GUID actual;
    DWORD e = ConvertInterfaceLuidToGuid(&luid, &actual);
    if (e) { SetLastError(e); return 0; }
    WCHAR path[MAX_PATH];
    UINT len = GetSystemDirectoryW(path, ARRAYSIZE(path));
    if (!len) return 0;
    if (len > ARRAYSIZE(path) - ARRAYSIZE(L"\\nci.dll")) {
        SetLastError(ERROR_INSUFFICIENT_BUFFER);
        return 0;
    }
    wcscpy(path + len, L"\\nci.dll");
    HMODULE dll = LoadLibraryW(path);
    if (!dll) return 0;
    SetName set_name = (SetName)(void *)GetProcAddress(dll, "NciSetConnectionName");
    e = set_name ? set_name(&actual, alias) : ERROR_PROC_NOT_FOUND;
    FreeLibrary(dll);
    if (e) SetLastError(e);
    return e == NO_ERROR;
}
