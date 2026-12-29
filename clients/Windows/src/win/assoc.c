/* Windows client GUI: per-user shell integration in the HKCU registry.
   assoc_apply makes Windows open .loft profile files and loft:// links with
   this loft.exe (or removes that), and login_apply adds or removes the
   "start at sign-in" entry. Both follow the switches in the settings window
   (g.prefs) and are called at start-up and when those switches change. */
#include "common.h"
#include "install.h"

/* reg_sz creates key root\sub if needed and sets its default value to the
   string value. Returns 1 on success. */
static int reg_sz(HKEY root, const wchar_t *sub, const wchar_t *value) {
    HKEY k = NULL;
    LONG e;
    if (!value) value = L"";
    e = RegCreateKeyExW(root, sub, 0, NULL, 0, KEY_SET_VALUE, NULL, &k, NULL);
    if (e != ERROR_SUCCESS) return 0;
    e = RegSetValueExW(k, NULL, 0, REG_SZ, (const BYTE *)value, (DWORD)((wcslen(value) + 1) * sizeof(wchar_t)));
    RegCloseKey(k);
    return e == ERROR_SUCCESS;
}

/* "loft.exe",-2 is the .loft document icon; -1 is the app icon. */
static void exe_icon(wchar_t *d, int n, int id) {
    wchar_t p[MAX_PATH];
    GetModuleFileNameW(NULL, p, MAX_PATH);
    _snwprintf(d, (size_t)n, L"\"%s\",-%d", p, id);
    if (n > 0) d[n - 1] = 0;
}

/* exe_cmd writes the shell "open" command for this exe: "path" "%1", where
   Windows puts the file or link in place of %1. */
static void exe_cmd(wchar_t *d, int n) {
    wchar_t p[MAX_PATH];
    GetModuleFileNameW(NULL, p, MAX_PATH);
    _snwprintf(d, (size_t)n, L"\"%s\" \"%%1\"", p);
    if (n > 0) d[n - 1] = 0;
}

/* The machine-wide choice is consumed once per user. A normal process
   does not need write access to Program Files to acknowledge the choice. */
static int associations_off(void) {
    FILETIME stamp, seen;
    wchar_t dir[MAX_PATH], registered[MAX_PATH];
    DWORD size = sizeof stamp;
    const wchar_t *key = L"Software\\a3app\\Loft";
    exe_dir(dir, MAX_PATH);
    if (install_location(registered) != 1 || wcsicmp(registered, dir)
        || RegGetValueW(HKEY_LOCAL_MACHINE, LOFT_UNINSTALL_KEY, L"AssocOff", RRF_RT_REG_BINARY,
                        NULL, &stamp, &size) || size != sizeof stamp) return 0;
    size = sizeof seen;
    if (!RegGetValueW(HKEY_CURRENT_USER, key, L"AssocOff", RRF_RT_REG_BINARY, NULL, &seen, &size)
        && size == sizeof seen && !CompareFileTime(&stamp, &seen)) return 0;
    RegSetKeyValueW(HKEY_CURRENT_USER, key, L"AssocOff", REG_BINARY, &stamp, sizeof stamp);
    return 1;
}

/* A different installation may share the same AppData folder. Startup may
   fill missing handlers, but never move or remove an existing registration. */
static int ownership(const wchar_t *path, const wchar_t *name, const wchar_t *expected) {
    wchar_t current[MAX_PATH + 64];
    DWORD size = sizeof current;
    LONG rc = RegGetValueW(HKEY_CURRENT_USER, path, name, RRF_RT_REG_SZ, NULL, current, &size);
    if (rc == ERROR_FILE_NOT_FOUND || rc == ERROR_PATH_NOT_FOUND) return 0;
    if (rc) return -1;
    return !wcsicmp(current, expected) ? 1 : 2;
}

static int startup_allowed(void) {
    wchar_t dir[MAX_PATH], registered[MAX_PATH];
    exe_dir(dir, MAX_PATH);
    int known = install_location(registered);
    return !known || (known == 1 && !wcsicmp(dir, registered));
}

static int remove_handler(const wchar_t *path) {
    LONG rc = RegDeleteTreeW(HKEY_CURRENT_USER, path);
    return !rc || rc == ERROR_FILE_NOT_FOUND || rc == ERROR_PATH_NOT_FOUND;
}

static int apply_handler(int link, int change, const wchar_t *cmd) {
    const wchar_t *root = link ? L"Software\\Classes\\loft" : L"Software\\Classes\\Loft.Profile";
    const wchar_t *command = link ? L"Software\\Classes\\loft\\shell\\open\\command" :
                                     L"Software\\Classes\\Loft.Profile\\shell\\open\\command";
    const wchar_t *ext = L"Software\\Classes\\.loft";
    int own = ownership(command, NULL, cmd);
    int enabled = link ? g.prefs.assoc_link : g.prefs.assoc_file;
    int extension = link ? 0 : ownership(ext, NULL, L"Loft.Profile");
    if (own < 0 || extension < 0) return 0;
    if (!change && (own || extension == 2 || !enabled)) return 1;
    if (!enabled) {
        if (own != 1) return 1;
        if (extension == 1 && RegDeleteKeyValueW(HKEY_CURRENT_USER, ext, NULL)) return 0;
        return remove_handler(root);
    }
    wchar_t icon[MAX_PATH + 16];
    exe_icon(icon, ARRAYSIZE(icon), link ? 1 : 2);
    if (!reg_sz(HKEY_CURRENT_USER, root, link ? L"URL:loft" : L"Loft profile") ||
        !reg_sz(HKEY_CURRENT_USER, command, cmd) ||
        !reg_sz(HKEY_CURRENT_USER, link ? L"Software\\Classes\\loft\\DefaultIcon" :
                                         L"Software\\Classes\\Loft.Profile\\DefaultIcon", icon)) return 0;
    if (link) {
        const wchar_t empty[] = L"";
        return !RegSetKeyValueW(HKEY_CURRENT_USER, root, L"URL Protocol", REG_SZ, empty, sizeof empty);
    }
    return reg_sz(HKEY_CURRENT_USER, ext, L"Loft.Profile");
}

int assoc_apply(int change) {
    wchar_t cmd[MAX_PATH + 32];
    if (!change && !startup_allowed()) return 1;
    if (!change && associations_off()) {
        g.prefs.assoc_file = g.prefs.assoc_link = 0;
        if (!store_save_prefs()) return 0;
        change = ID_DEFAULTS;
    }
    exe_cmd(cmd, ARRAYSIZE(cmd));
    return (change == ID_ASSOC_L || apply_handler(0, change, cmd)) &&
           (change == ID_ASSOC_F || apply_handler(1, change, cmd));
}

int login_apply(int change) {
    if (!change && !startup_allowed()) return 1;
    const wchar_t *run = L"Software\\Microsoft\\Windows\\CurrentVersion\\Run";
    wchar_t p[MAX_PATH], cmd[MAX_PATH + 16];
    DWORD n = GetModuleFileNameW(NULL, p, MAX_PATH);
    if (!n || n >= MAX_PATH) return 0;
    swprintf(cmd, ARRAYSIZE(cmd), L"\"%ls\" --tray", p);
    int own = ownership(run, L"Loft", cmd);
    if (own < 0) return 0;
    if (!change && (own || !g.prefs.login)) return 1;
    if (!g.prefs.login) return own != 1 || !RegDeleteKeyValueW(HKEY_CURRENT_USER, run, L"Loft");
    return !RegSetKeyValueW(HKEY_CURRENT_USER, run, L"Loft", REG_SZ, cmd, (DWORD)((wcslen(cmd)+1)*sizeof *cmd));
}
