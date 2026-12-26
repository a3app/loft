/* Machine-wide install metadata. Keep a snapshot until the application and
   service have started. Portable updates never create an uninstall entry. */
#define WIN32_LEAN_AND_MEAN
#include "registration.h"
#include <shlobj.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define COUNT(a) (sizeof(a) / sizeof((a)[0]))
static const wchar_t *const fields[] = {
    L"DisplayName", L"DisplayVersion", L"Publisher", L"InstallLocation",
    L"UninstallString", L"DisplayIcon", L"NoModify", L"NoRepair", L"AssocOff"
};

typedef struct {
    DWORD type, size;
    BYTE bytes[2 * (MAX_PATH + 64)];
    int present;
} Value;

struct Registration {
    Value values[COUNT(fields)];
    wchar_t link[MAX_PATH], backup[MAX_PATH];
    int key_existed, link_existed, link_changed, key_changed;
};

int install_location(wchar_t *dir) {
    DWORD size = MAX_PATH * sizeof(wchar_t);
    wchar_t raw[MAX_PATH];
    LONG err = RegGetValueW(HKEY_LOCAL_MACHINE, LOFT_UNINSTALL_KEY, L"InstallLocation",
                            RRF_RT_REG_SZ, NULL, raw, &size);
    if (err == ERROR_FILE_NOT_FOUND || err == ERROR_PATH_NOT_FOUND) return 0;
    if (err || !install_normalize(raw, dir)) return -1;
    return 1;
}

static int shortcut(const wchar_t *dir, const wchar_t *link) {
    IShellLinkW *sl = NULL;
    IPersistFile *pf = NULL;
    wchar_t exe[MAX_PATH];
    if (!layout_join(exe, dir, L"loft.exe")) return 0;
    HRESULT init = CoInitialize(NULL);
    if (FAILED(init) && init != RPC_E_CHANGED_MODE) return 0;
    int ok = SUCCEEDED(CoCreateInstance(&CLSID_ShellLink, NULL, CLSCTX_INPROC_SERVER,
                                        &IID_IShellLinkW, (void **)&sl))
        && SUCCEEDED(sl->lpVtbl->SetPath(sl, exe))
        && SUCCEEDED(sl->lpVtbl->SetWorkingDirectory(sl, dir))
        && SUCCEEDED(sl->lpVtbl->SetDescription(sl, L"Loft"))
        && SUCCEEDED(sl->lpVtbl->QueryInterface(sl, &IID_IPersistFile, (void **)&pf))
        && SUCCEEDED(pf->lpVtbl->Save(pf, link, TRUE));
    if (pf) pf->lpVtbl->Release(pf);
    if (sl) sl->lpVtbl->Release(sl);
    if (SUCCEEDED(init)) CoUninitialize();
    return ok;
}

Registration *registration_save(const wchar_t *work) {
    HKEY k = NULL;
    wchar_t menu[MAX_PATH];
    Registration *r = calloc(1, sizeof *r);
    if (!r) return NULL;
    LONG rc = RegOpenKeyExW(HKEY_LOCAL_MACHINE, LOFT_UNINSTALL_KEY, 0, KEY_QUERY_VALUE, &k);
    if (rc != ERROR_FILE_NOT_FOUND && rc != ERROR_SUCCESS) goto fail;
    if (!rc) {
        r->key_existed = 1;
        for (size_t i = 0; i < COUNT(fields); i++) {
            Value *v = &r->values[i];
            v->size = sizeof v->bytes;
            rc = RegQueryValueExW(k, fields[i], NULL, &v->type, v->bytes, &v->size);
            if (rc && rc != ERROR_FILE_NOT_FOUND) goto fail;
            v->present = rc == ERROR_SUCCESS;
        }
        RegCloseKey(k);
        k = NULL;
    }
    if (SHGetFolderPathW(NULL, CSIDL_COMMON_PROGRAMS, NULL, 0, menu) != S_OK
        || !layout_join(r->link, menu, L"Loft.lnk")
        || !layout_join(r->backup, work, L"previous.lnk")) goto fail;
    DWORD attr = GetFileAttributesW(r->link);
    if (attr != INVALID_FILE_ATTRIBUTES) {
        if (!r->key_existed || (attr & (FILE_ATTRIBUTE_REPARSE_POINT | FILE_ATTRIBUTE_DIRECTORY)) ||
            !CopyFileW(r->link, r->backup, TRUE)) goto fail;
        r->link_existed = 1;
    } else if (GetLastError() != ERROR_FILE_NOT_FOUND) goto fail;
    return r;
fail:
    if (k) RegCloseKey(k);
    free(r);
    return NULL;
}

static int set_string(HKEY k, const wchar_t *name, const wchar_t *value) {
    return RegSetValueExW(k, name, 0, REG_SZ, (const BYTE *)value,
                           (DWORD)((wcslen(value) + 1) * sizeof(wchar_t))) == ERROR_SUCCESS;
}

static int absent(LONG rc) {
    return rc == ERROR_SUCCESS || rc == ERROR_FILE_NOT_FOUND || rc == ERROR_PATH_NOT_FOUND;
}

int registration_apply(Registration *r, const wchar_t *dir, InstallMode mode, int assoc) {
    HKEY k;
    wchar_t exe[MAX_PATH], stub[MAX_PATH], command[MAX_PATH + 32], ver[32];
    DWORD one = 1;
    if (!r) return 1;
    if (mode == LOFT_REMOVE) {
        if (r->link_existed && !DeleteFileW(r->link)) return 0;
        r->link_changed = r->link_existed;
        if (RegDeleteKeyW(HKEY_LOCAL_MACHINE, LOFT_UNINSTALL_KEY)) return 0;
        r->key_changed = 1;
        return 1;
    }
    if (!layout_join(exe, dir, L"loft.exe") || !layout_join(stub, dir, LOFT_SETUP_PATH)
        || !MultiByteToWideChar(CP_UTF8, 0, LOFT_VERSION, -1, ver, COUNT(ver))) return 0;
    swprintf(command, COUNT(command), L"\"%ls\" --uninstall", stub);
    if (mode == LOFT_SETUP) {
        r->link_changed = 1;
        if (!shortcut(dir, r->link)) return 0;
    }
    if (RegCreateKeyExW(HKEY_LOCAL_MACHINE, LOFT_UNINSTALL_KEY, 0, NULL, 0,
                        KEY_SET_VALUE, NULL, &k, NULL)) return 0;
    r->key_changed = 1;
    int ok = set_string(k, L"DisplayName", L"Loft") && set_string(k, L"DisplayVersion", ver)
        && set_string(k, L"Publisher", L"a3app") && set_string(k, L"InstallLocation", dir)
        && set_string(k, L"UninstallString", command) && set_string(k, L"DisplayIcon", exe)
        && !RegSetValueExW(k, L"NoModify", 0, REG_DWORD, (const BYTE *)&one, sizeof one)
        && !RegSetValueExW(k, L"NoRepair", 0, REG_DWORD, (const BYTE *)&one, sizeof one);
    if (ok && mode == LOFT_SETUP) {
        FILETIME when;
        GetSystemTimeAsFileTime(&when);
        ok = assoc ? absent(RegDeleteValueW(k, L"AssocOff"))
                   : !RegSetValueExW(k, L"AssocOff", 0, REG_BINARY, (const BYTE *)&when, sizeof when);
    }
    RegCloseKey(k);
    return ok;
}

int registration_finish(Registration *r, int commit) {
    int ok = 1;
    HKEY k;
    if (!r) return 1;
    if (!commit && r->key_changed) {
        if (!r->key_existed) ok = absent(RegDeleteKeyW(HKEY_LOCAL_MACHINE, LOFT_UNINSTALL_KEY));
        else if (RegCreateKeyExW(HKEY_LOCAL_MACHINE, LOFT_UNINSTALL_KEY, 0, NULL, 0,
                                 KEY_SET_VALUE, NULL, &k, NULL)) ok = 0;
        else {
            for (size_t i = 0; i < COUNT(fields); i++) {
                Value *v = &r->values[i];
                if (v->present) {
                    if (RegSetValueExW(k, fields[i], 0, v->type, v->bytes, v->size)) ok = 0;
                } else if (!absent(RegDeleteValueW(k, fields[i]))) ok = 0;
            }
            RegCloseKey(k);
        }
    }
    if (!commit && r->link_changed) {
        if (r->link_existed) {
            if (!CopyFileW(r->backup, r->link, FALSE)) ok = 0;
        } else if (!DeleteFileW(r->link) && GetLastError() != ERROR_FILE_NOT_FOUND) ok = 0;
    }
    if (r->link_existed && ok && !DeleteFileW(r->backup)) ok = 0;
    free(r);
    return ok;
}

static int user_value(const wchar_t *key, const wchar_t *name, const wchar_t *expected) {
    wchar_t value[MAX_PATH + 32];
    DWORD n = sizeof value;
    return !RegGetValueW(HKEY_CURRENT_USER, key, name, RRF_RT_REG_SZ, NULL, value, &n)
        && !wcsicmp(value, expected);
}

/* Never remove a handler or startup entry now belonging to another copy. */
void registration_clear_user(const wchar_t *dir) {
    const wchar_t *run = L"Software\\Microsoft\\Windows\\CurrentVersion\\Run";
    wchar_t cmd[MAX_PATH + 32];
    HKEY k;
    swprintf(cmd, COUNT(cmd), L"\"%ls\\loft.exe\" --tray", dir);
    if (user_value(run, L"Loft", cmd) && !RegOpenKeyExW(HKEY_CURRENT_USER, run, 0, KEY_SET_VALUE, &k)) {
        RegDeleteValueW(k, L"Loft");
        RegCloseKey(k);
    }
    swprintf(cmd, COUNT(cmd), L"\"%ls\\loft.exe\" \"%%1\"", dir);
    if (user_value(L"Software\\Classes\\Loft.Profile\\shell\\open\\command", NULL, cmd)) {
        if (user_value(L"Software\\Classes\\.loft", NULL, L"Loft.Profile"))
            RegDeleteTreeW(HKEY_CURRENT_USER, L"Software\\Classes\\.loft");
        RegDeleteTreeW(HKEY_CURRENT_USER, L"Software\\Classes\\Loft.Profile");
    }
    if (user_value(L"Software\\Classes\\loft\\shell\\open\\command", NULL, cmd))
        RegDeleteTreeW(HKEY_CURRENT_USER, L"Software\\Classes\\loft");
}
