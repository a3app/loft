/* The profile id is local to a Windows account. The account is derived
   from the pipe client's process, never from a field supplied by the GUI. */
#define WIN32_LEAN_AND_MEAN
#define COBJMACROS
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <iphlpapi.h>
#include <bcrypt.h>
#include <netcon.h>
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

/* Rename the exact live interface. In particular, Win7 can assign a
   different GUID from the one requested at adapter creation. */
int adapter_rename(NET_LUID luid, const WCHAR *alias) {
    static const GUID manager = {0xba126ad1,0x2166,0x11d1,{0xb1,0xd0,0,0x80,0x5f,0xc1,0x27,0x0e}};
    static const GUID iid = {0xc08956a2,0x1cd3,0x11d1,{0xb1,0xc5,0,0x80,0x5f,0xc1,0x27,0x0e}};
    GUID actual;
    if (ConvertInterfaceLuidToGuid(&luid, &actual) || FAILED(CoInitializeEx(NULL, COINIT_MULTITHREADED))) return 0;
    WCHAR path[MAX_PATH];
    UINT len = GetSystemDirectoryW(path, ARRAYSIZE(path));
    HMODULE dll = NULL;
    if (len && len < ARRAYSIZE(path) - ARRAYSIZE(L"\\netshell.dll")) {
        wcscpy(path + len, L"\\netshell.dll");
        dll = LoadLibraryW(path);
    }
    typedef void (WINAPI *FreeProps)(NETCON_PROPERTIES *);
    FreeProps release = dll ? (FreeProps)(void *)GetProcAddress(dll, "NcFreeNetconProperties") : NULL;
    INetConnectionManager *m = NULL;
    IEnumNetConnection *list = NULL;
    int renamed = 0;
    if (release && SUCCEEDED(CoCreateInstance(&manager, NULL, CLSCTX_ALL, &iid, (void **)&m)) &&
        SUCCEEDED(INetConnectionManager_EnumConnections(m, NCME_DEFAULT, &list))) {
        INetConnection *item;
        ULONG got;
        while (IEnumNetConnection_Next(list, 1, &item, &got) == S_OK) {
            NETCON_PROPERTIES *props = NULL;
            if (SUCCEEDED(INetConnection_GetProperties(item, &props))) {
                if (IsEqualGUID(&actual, &props->guidId))
                    renamed = SUCCEEDED(INetConnection_Rename(item, alias));
                release(props);
            }
            INetConnection_Release(item);
            if (renamed) break;
        }
        IEnumNetConnection_Release(list);
    }
    if (m) INetConnectionManager_Release(m);
    if (dll) FreeLibrary(dll);
    CoUninitialize();
    return renamed;
}
