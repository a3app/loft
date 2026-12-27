/* A portable application remains in its user's directory. Only the SCM
   binary and Wintun live under Program Files. The owner record can be read
   by the desktop but is never used as a destination for SYSTEM writes. */
#define WIN32_LEAN_AND_MEAN
#include "update.h"
#include "service_control.h"
#include <aclapi.h>
#include <sddl.h>
#include <shlobj.h>
#include <stdlib.h>

static int trusted(PSID sid, PSID installer) {
    return IsWellKnownSid(sid, WinLocalSystemSid) || IsWellKnownSid(sid, WinBuiltinAdministratorsSid)
        || EqualSid(sid, installer);
}

/* Check the entire path, including the parent directories from which a
   user could rename a child. Do not follow junctions or user-owned paths. */
static int protected_folder(wchar_t *path, PSID installer, int parent) {
    DWORD attr = GetFileAttributesW(path);
    PSID owner;
    PACL acl;
    PSECURITY_DESCRIPTOR sd = NULL;
    DWORD writes = WRITE_DAC | WRITE_OWNER | DELETE | FILE_DELETE_CHILD | FILE_WRITE_ATTRIBUTES
        | GENERIC_ALL | GENERIC_WRITE;
    if (!parent) writes |= FILE_ADD_FILE | FILE_ADD_SUBDIRECTORY;
    if (attr == INVALID_FILE_ATTRIBUTES || !(attr & FILE_ATTRIBUTE_DIRECTORY)
        || (attr & FILE_ATTRIBUTE_REPARSE_POINT)
        || GetNamedSecurityInfoW(path, SE_FILE_OBJECT, OWNER_SECURITY_INFORMATION | DACL_SECURITY_INFORMATION,
                                 &owner, NULL, &acl, NULL, &sd) != ERROR_SUCCESS) return 0;
    int ok = owner && trusted(owner, installer) && acl;
    for (DWORD i = 0; ok && i < acl->AceCount; i++) {
        ACCESS_ALLOWED_ACE *ace;
        if (!GetAce(acl, i, (void **)&ace)) { ok = 0; break; }
        if (ace->Header.AceFlags & INHERIT_ONLY_ACE || ace->Header.AceType == ACCESS_DENIED_ACE_TYPE) continue;
        if (ace->Header.AceType != ACCESS_ALLOWED_ACE_TYPE ||
            ((ace->Mask & writes) && !trusted(&ace->SidStart, installer))) ok = 0;
    }
    LocalFree(sd);
    return ok;
}

int service_protected(const wchar_t *dir) {
    wchar_t path[MAX_PATH];
    if (!dir || wcslen(dir) >= MAX_PATH || dir[1] != L':' || dir[2] != L'\\' || !dir[3]) return 0;
    PSID installer;
    /* NT SERVICE\TrustedInstaller owns Program Files. */
    if (!ConvertStringSidToSidW(L"S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464", &installer))
        return 0;
    wcscpy(path, dir);
    int ok = 1;
    for (wchar_t *p = path + 3; ok && *p; p++) {
        if (*p != L'\\') continue;
        *p = 0;
        ok = protected_folder(path, installer, 1);
        *p = L'\\';
    }
    ok = ok && protected_folder(path, installer, 0)
        && layout_join(path, dir, L"bin") && protected_folder(path, installer, 0)
        && layout_join(path, dir, L"lang");
    if (ok) {
        DWORD attr = GetFileAttributesW(path);
        ok = attr == INVALID_FILE_ATTRIBUTES ? GetLastError() == ERROR_FILE_NOT_FOUND
                                            : protected_folder(path, installer, 0);
    }
    LocalFree(installer);
    return ok;
}

int portable_root(wchar_t *root) {
    wchar_t base[MAX_PATH];
    return SHGetFolderPathW(NULL, CSIDL_PROGRAM_FILES, NULL, 0, base) == S_OK
        && layout_join(root, base, L"Loft Tunnel");
}

static int owner_matches(const wchar_t *root, const wchar_t *dir) {
    wchar_t path[MAX_PATH], owner[MAX_PATH];
    DWORD got;
    if (!service_protected(root) || !layout_join(path, root, L"owner.dat")) return -1;
    HANDLE h = CreateFileW(path, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING,
                           FILE_FLAG_OPEN_REPARSE_POINT, NULL);
    if (h == INVALID_HANDLE_VALUE) return -1;
    int valid = ReadFile(h, owner, sizeof owner, &got, NULL) && got >= 2 * sizeof(wchar_t)
        && got % sizeof(wchar_t) == 0 && !owner[got / sizeof(wchar_t) - 1]
        && got == (wcslen(owner) + 1) * sizeof(wchar_t);
    CloseHandle(h);
    return valid ? !wcsicmp(dir, owner) : -1;
}

/* Return 1 for an owned service, 0 for no service or another copy and -1
   for an indeterminate SCM state. A missing marker cannot grant ownership. */
int portable_target(const wchar_t *dir, wchar_t *service) {
    wcscpy(service, dir);
    int own = service_owned(dir);
    if (own) return own;
    wchar_t root[MAX_PATH];
    if (!portable_root(root)) return -1;
    int split = service_owned(root);
    if (split <= 0) return split;
    int match = owner_matches(root, dir);
    if (match != 1) return match;
    wcscpy(service, root);
    return 1;
}

static int copy_binary(const wchar_t *root, const wchar_t *dir, const wchar_t *name) {
    wchar_t src[MAX_PATH], dest[MAX_PATH];
    LARGE_INTEGER size;
    BYTE *data = NULL;
    DWORD got;
    if (!layout_join(src, dir, name) || !layout_join(dest, root, name)) return 0;
    HANDLE h = CreateFileW(src, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING,
                           FILE_FLAG_OPEN_REPARSE_POINT, NULL);
    if (h == INVALID_HANDLE_VALUE) return 0;
    /* Create a new file inheriting the protected destination ACL. */
    int ok = GetFileSizeEx(h, &size) && size.QuadPart > 0 && size.QuadPart <= UPDATE_MAX_ZIP
          && (data = malloc(size.LowPart)) && ReadFile(h, data, size.LowPart, &got, NULL)
          && got == size.LowPart && update_write_file(dest, data, got);
    CloseHandle(h);
    free(data);
    return ok;
}

static int clear_files(const wchar_t *root) {
    static const wchar_t *const files[] = {LOFT_SERVICE_PATH, LOFT_WINTUN_PATH, L"owner.dat"};
    wchar_t path[MAX_PATH];
    for (unsigned i = 0; i < 3; i++) {
        if (!layout_join(path, root, files[i])) return 0;
        if (!DeleteFileW(path) && GetLastError() != ERROR_FILE_NOT_FOUND) return 0;
    }
    return layout_join(path, root, L"bin") && RemoveDirectoryW(path) && RemoveDirectoryW(root);
}

int portable_remove(const wchar_t *root, const wchar_t *dir) {
    return owner_matches(root, dir) == 1 && clear_files(root);
}

int portable_create(const wchar_t *root, const wchar_t *dir) {
    PSECURITY_DESCRIPTOR sd = NULL;
    wchar_t path[MAX_PATH];
    if (!ConvertStringSecurityDescriptorToSecurityDescriptorW(
          L"O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;GRGX;;;BU)",
          SDDL_REVISION_1, &sd, NULL)) return 0;
    SECURITY_ATTRIBUTES sa = {sizeof sa, sd, FALSE};
    int created = CreateDirectoryW(root, &sa);
    LocalFree(sd);
    if (!created) return 0; /* Never adopt an existing directory. */
    if (!layout_join(path, root, L"bin") || !CreateDirectoryW(path, NULL)) {
        RemoveDirectoryW(root);
        return 0;
    }
    if (!service_protected(root) || !copy_binary(root, dir, LOFT_SERVICE_PATH)
        || !copy_binary(root, dir, LOFT_WINTUN_PATH) || !layout_join(path, root, L"owner.dat")
        || !update_write_file(path, (const BYTE *)dir, (DWORD)((wcslen(dir) + 1) * sizeof(wchar_t)))) {
        clear_files(root);
        return 0;
    }
    return 1;
}
