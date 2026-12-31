/* Windows client GUI: on-disk storage under %APPDATA%\loft (prefs.yaml,
   profiles/, active, routes.txt), plus import and export of profile files.
   Keys go to key.c; parsing and writing use the portable core in src/
   (profile.c, share.c, routes.c). */
#include "common.h"
#include "store_tx.h"

/* store_root writes the path of the user's data folder %APPDATA%\loft into
   d, creating the folder if it is missing. Returns 0 when the AppData path
   cannot be found. */
int store_root(wchar_t *d, int n) {
#ifdef LOFT_UI_TEST
    extern wchar_t test_store[MAX_PATH];
    if (!test_store[0]) abort();
    lstrcpynW(d, test_store, n);
    return 1;
#else
    wchar_t app[MAX_PATH];
    if (!d || n <= 0) return 0;
    d[0] = 0;
    if (FAILED(SHGetFolderPathW(NULL, CSIDL_APPDATA, NULL, 0, app))) return 0;
    if (wcslen(app) + 6 >= (size_t)n || wcslen(app) + 86 >= MAX_PATH) return 0;
    path_join(d, n, app, L"loft");
    return CreateDirectoryW(d, NULL) || GetLastError() == ERROR_ALREADY_EXISTS;
#endif
}

/* subdir builds the path of a folder inside the data folder (for example
   "profiles") and creates it if needed. */
static void subdir(const wchar_t *name, wchar_t *d, int n) {
    wchar_t root[MAX_PATH];
    store_root(root, MAX_PATH);
    path_join(d, n, root, name);
    CreateDirectoryW(d, NULL);
}

/* profile_path builds the file path profiles\<id>.yaml for a profile. */
static void profile_path(const char *id, wchar_t *d, int n) {
    wchar_t dir[MAX_PATH], wname[96];
    char name[96];
    subdir(L"profiles", dir, MAX_PATH);
    snprintf(name, sizeof name, "%s.yaml", id);
    widen(name, wname, 96);
    path_join(d, n, dir, wname);
}

/* The filename is also the DPAPI key name. Never derive it again from
   an editable label, even for files written by earlier releases. */
static int profile_id(const wchar_t *file, char *id) {
    size_t n = wcslen(file);
    if (n <= 5 || n - 5 >= LOFT_ID || _wcsicmp(file + n - 5, L".yaml")) return 0;
    for (size_t i = 0; i < n - 5; i++) {
        wchar_t c = file[i];
        if (!((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
              (c >= '0' && c <= '9') || c == '-' || c == '_')) return 0;
        id[i] = (char)c;
    }
    id[n-5] = 0;
    return 1;
}

static int missing(const wchar_t *path) {
    if (GetFileAttributesW(path) != INVALID_FILE_ATTRIBUTES) return 0;
    DWORD e = GetLastError();
    return e == ERROR_FILE_NOT_FOUND || e == ERROR_PATH_NOT_FOUND;
}

static int unique_id(LoftParsed *batch, int index) {
    LoftProfile *p = &batch[index].p;
    char base[LOFT_ID];
    wchar_t path[MAX_PATH], root[MAX_PATH], session[MAX_PATH], wid[LOFT_ID];
    if (!store_root(root, MAX_PATH) || !layout_join(session, root, L"sessions")) return 0;
    loft_slug(p->name, base, sizeof base);
    for (int n = 1; n <= 999; n++) {
        if (n == 1) loft_strlcpy(p->id, sizeof p->id, base);
        else snprintf(p->id, sizeof p->id, "%.35s-%d", base, n);
        int used = 0;
        for (int j = 0; j < index; j++) if (loft_strieq(p->id, batch[j].p.id)) used = 1;
        if (used) continue;
        profile_path(p->id, path, MAX_PATH);
        if (!missing(path) || key_exists(p->id)) continue;
        if (widen(p->id, wid, LOFT_ID) && layout_join(path, session, wid) && missing(path)) return 1;
    }
    return 0;
}

/* DPAPI first, then replace the old plaintext YAML. If either step fails,
   the original profile remains recoverable and is never auto-connected. */
static int migrate_key(const wchar_t *path, LoftParsed *ps) {
    char saved[LOFT_KEY] = {0}, yaml[16384];
    int ok = (key_exists(ps->p.id) || key_save(ps->p.id, ps->key)) &&
             key_load(ps->p.id, saved, sizeof saved) && !strcmp(saved, ps->key) &&
             loft_profile_yaml(&ps->p, NULL, yaml, sizeof yaml) && file_write(path, yaml);
    loft_wipe(saved, sizeof saved);
    return ok;
}

static int utf8(const char *s) {
    return MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, s, -1, NULL, 0) > 0;
}

void store_load(void) {
    wchar_t root[MAX_PATH], path[MAX_PATH], dir[MAX_PATH];
    WIN32_FIND_DATAW fd;
    loft_prefs_default(&g.prefs);
    loft_routes_default(&g.routes);
    g.routes_invalid = g.profiles_invalid = g.prefs_invalid = 0;
    g.nprof = 0;
    g.active = -1;
    g.store_failed = !store_root(root, MAX_PATH) || !store_recover();
    if (g.store_failed) return;
    path_join(path, MAX_PATH, root, L"prefs.yaml");
    char *text = file_read(path);
    int has_selection = 0;
    if (text && *text && utf8(text) && strchr(text, ':')) {
        g.prefs_invalid = !loft_prefs_load(&g.prefs, text);
        has_selection = loft_starts(text, "active:") || strstr(text, "\nactive:") != NULL;
    } else g.prefs_invalid = !missing(path);
    free(text);
    if (!has_selection && !g.prefs_invalid) {
        path_join(path, MAX_PATH, root, L"active");
        text = file_read(path);
        if (text) {
            loft_trim(text);
            if (strlen(text) < LOFT_ID) strcpy(g.prefs.active, text);
            else g.prefs_invalid = 1;
            free(text);
        } else if (!missing(path)) g.prefs_invalid = 1;
    }
    path_join(path, MAX_PATH, root, L"routes.txt");
    text = file_read(path);
    g.routes_invalid = text ? !utf8(text) || !loft_routes_load(&g.routes, text) : !missing(path);
    free(text);
    subdir(L"profiles", dir, MAX_PATH);
    path_join(path, MAX_PATH, dir, L"*.yaml");
    HANDLE h = FindFirstFileW(path, &fd);
    if (h != INVALID_HANDLE_VALUE) {
        do {
            wchar_t fp[MAX_PATH];
            LoftParsed ps = {0};
            if (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) continue;
            if (g.nprof >= LOFT_PROFILES || (fd.dwFileAttributes & FILE_ATTRIBUTE_REPARSE_POINT)
                || !profile_id(fd.cFileName, ps.p.id) || !layout_join(fp, dir, fd.cFileName)) {
                g.profiles_invalid++;
                continue;
            }
            text = file_read(fp);
            int ok = text && utf8(text) && loft_parse_blob(text, NULL, &ps, 1) == 1
                     && profile_id(fd.cFileName, ps.p.id);
            if (text) { loft_wipe(text, strlen(text)); free(text); }
            if (ok && *ps.key) ok = migrate_key(fp, &ps);
            loft_wipe(ps.key, sizeof ps.key);
            if (!ok) { g.profiles_invalid++; continue; }
            ps.p.has_key = key_exists(ps.p.id);
            g.prof[g.nprof++] = ps.p;
        } while (FindNextFileW(h, &fd));
        if (GetLastError() != ERROR_NO_MORE_FILES) g.profiles_invalid++;
        FindClose(h);
    } else if (GetLastError() != ERROR_FILE_NOT_FOUND) g.profiles_invalid++;
    for (int i = 0; i < g.nprof; i++)
        if (loft_streq(g.prof[i].id, g.prefs.active)) g.active = i;
    if (g.active < 0 && *g.prefs.active) g.profiles_invalid++;
}

static int write_prefs(const LoftPrefs *prefs) {
    wchar_t root[MAX_PATH], path[MAX_PATH];
    char buf[4096];
    if (g.store_failed || g.prefs_invalid || !store_root(root, MAX_PATH) ||
        !loft_prefs_save(prefs, buf, sizeof buf) || !layout_join(path, root, L"prefs.yaml")) return 0;
    return file_write(path, buf);
}

int store_save_prefs(void) {
    LoftPrefs next = g.prefs;
    if (g.active >= 0 && g.active < g.nprof) strcpy(next.active, g.prof[g.active].id);
    if (!write_prefs(&next)) return 0;
    g.prefs = next;
    return 1;
}

int store_save_active(void) { return store_save_prefs(); }

static int write_profile(const LoftParsed *p) {
    wchar_t path[MAX_PATH];
    char yaml[16384];
    profile_path(p->p.id, path, MAX_PATH);
    return loft_profile_yaml(&p->p, NULL, yaml, sizeof yaml) && utf8(yaml)
        && (!*p->key || key_save(p->p.id, p->key)) && file_write(path, yaml);
}

int store_update_profile(int i, LoftParsed *p) {
    if (!p || i < 0 || i >= g.nprof || !loft_normalize(p)) return 0;
    strcpy(p->p.id, g.prof[i].id);
    StoreTxn t = {0};
    if (!store_track(&t, ST_PROFILE, p->p.id) || (*p->key && !store_track(&t, ST_KEY, p->p.id))
        || !store_begin(&t)) return 0;
    if (!store_finish(&t, write_profile(p))) return 0;
    p->p.has_key = *p->key || g.prof[i].has_key;
    g.prof[i] = p->p;
    return 1;
}

/* store_save_routes writes the split-routing lists to routes.txt. */
int store_save_routes(const LoftRoutes *routes) {
    wchar_t root[MAX_PATH], path[MAX_PATH];
    if (g.store_failed) return 0;
    char *buf = (char *)malloc(256 * 1024);
    int ok;
    if (!buf) return 0;
    ok = loft_routes_save(routes, buf, 256 * 1024);
    if (!ok) {
        free(buf);
        return 0;
    }
    if (!store_root(root, MAX_PATH)) {
        free(buf);
        return 0;
    }
    path_join(path, MAX_PATH, root, L"routes.txt");
    ok = file_write(path, buf);
    free(buf);
    return ok;
}

/* Selection is an explicit action. Creating a profile in the editor selects
   it. Importing a batch leaves the user's previous choice untouched. */
static int add_batch(LoftParsed *ps, int n, int select_new) {
    if (n < 1 || n > LOFT_PROFILES - g.nprof) return 0;
    StoreTxn t = {.adding = 1};
    LoftPrefs next = g.prefs;
    for (int i = 0; i < n; i++) {
        if (!loft_normalize(&ps[i]) || !unique_id(ps, i) ||
            !store_track(&t, ST_PROFILE, ps[i].p.id) ||
            (*ps[i].key && !store_track(&t, ST_KEY, ps[i].p.id))) return 0;
    }
    if (!store_track(&t, ST_PREFS, "") || g.prefs_invalid || !store_begin(&t)) return 0;
    next.first_done = 1;
    if (select_new) strcpy(next.active, ps[0].p.id);
    int ok = 1;
    for (int i = 0; ok && i < n; i++) ok = write_profile(&ps[i]);
    if (!store_finish(&t, ok && write_prefs(&next))) return 0;
    if (select_new) g.active = g.nprof;
    g.prefs = next;
    for (int i = 0; i < n; i++) g.prof[g.nprof++] = ps[i].p;
    return 1;
}

int store_add_parsed(LoftParsed *p) {
    if (!p) return -1;
    int ok = add_batch(p, 1, 1);
    loft_wipe(p->key, sizeof p->key);
    return ok ? g.active : -1;
}

/* Older clients kept the selected ID in a separate file. Remove that
   fallback with its profile, preserving another profile's selection. */
static int track_legacy_selection(StoreTxn *t, const char *id) {
    wchar_t root[MAX_PATH], path[MAX_PATH];
    if (!store_root(root, MAX_PATH) || !layout_join(path, root, L"active")) return 0;
    char *text = file_read(path);
    if (!text) return missing(path);
    loft_trim(text);
    int ok = !loft_streq(text, id) || store_track(t, ST_LEGACY_ACTIVE, "");
    free(text);
    return ok;
}

int store_delete_profile(int i) {
    if (i < 0 || i >= g.nprof || g.prefs_invalid) return 0;
    const char *id = g.prof[i].id;
    StoreTxn t = {0};
    LoftPrefs next = g.prefs;
    if (i == g.active) next.active[0] = 0;
    if (!store_track(&t, ST_PROFILE, id) || !store_track(&t, ST_KEY, id) ||
        !store_track(&t, ST_SESSION, id) || !store_track(&t, ST_PREFS, "") || !track_legacy_selection(&t, id) ||
        !store_begin(&t) || !store_finish(&t, write_prefs(&next))) return 0;
    g.prefs = next;
    if (g.active == i) g.active = -1;
    else if (g.active > i) g.active--;
    g.nprof--;
    memmove(&g.prof[i], &g.prof[i+1], (g.nprof-i)*sizeof g.prof[0]);
    memset(&g.prof[g.nprof], 0, sizeof g.prof[0]);
    return 1;
}

/* Compare serialized, non-secret settings first. Only read an existing
   credential when the rest matches, and never replace it on reimport. */
static int same_profile(LoftProfile a, LoftProfile b) {
    char x[16384], y[16384];
    if (strcmp(a.name, b.name) || strcmp(a.url, b.url)) return 0;
    if (!strcmp(a.fronts, a.kind)) a.fronts[0] = 0;
    if (!strcmp(b.fronts, b.kind)) b.fronts[0] = 0;
    return loft_profile_yaml(&a, NULL, x, sizeof x) && loft_profile_yaml(&b, NULL, y, sizeof y) && !strcmp(x, y);
}

static int filter_import(LoftParsed *ps, int n) {
    int count = 0;
    for (int i = 0; i < n; i++) {
        int duplicate = 0;
        for (int j = 0; j < count && !duplicate; j++)
            duplicate = same_profile(ps[i].p, ps[j].p) && !strcmp(ps[i].key, ps[j].key);
        for (int j = 0; j < g.nprof && !duplicate; j++) {
            if (!same_profile(ps[i].p, g.prof[j])) continue;
            char key[LOFT_KEY] = {0};
            int ok = !g.prof[j].has_key || key_load(g.prof[j].id, key, sizeof key);
            duplicate = ok && !strcmp(key, ps[i].key);
            loft_wipe(key, sizeof key);
            if (!ok) return -1;
        }
        if (!duplicate) {
            if (count != i) ps[count] = ps[i];
            count++;
        }
    }
    return count;
}

#ifdef LOFT_UI_TEST
int test_import_profiles(LoftParsed *ps, int n) {
    n = filter_import(ps, n);
    return n <= 0 ? n : add_batch(ps, n, 0) ? n : -1;
}
#endif

static int confirm_import(LoftParsed *ps, int n) {
    /* Keep pages short on small Windows 7 displays. Commit only after
       confirmation of the entire batch. Never display query parameters. */
    for (int i = 0; i < n; i += 5) {
        wchar_t msg[4096], header[320];
        widen(loft_t("import.preview"), header, ARRAYSIZE(header));
        swprintf(msg, ARRAYSIZE(msg), L"%ls (%d–%d / %d)\n", header, i+1, min(i+5, n), n);
        for (int j = i; j < min(i+5, n); j++) {
            const LoftProfile *p = &ps[j].p;
            const char *host = strstr(p->url, "://");
            host = host ? host+3 : p->url;
            char line[768];
            wchar_t label[768];
            snprintf(line, sizeof line, "\n%s\n%s  %.*s   %s   SOCKS %s\n", p->name, p->kind,
                     (int)strcspn(host, "/?#"), host, p->tun ? "TUN" : "", *p->socks ? p->socks : "off");
            if (!widen(line, label, ARRAYSIZE(label)) || wcslen(msg) + wcslen(label) >= ARRAYSIZE(msg)) return 0;
            wcscat(msg, label);
        }
        if (MessageBoxW(GetActiveWindow(), msg, L"Loft", MB_OKCANCEL | MB_ICONQUESTION | MB_DEFBUTTON2) != IDOK) return 0;
    }
    return 1;
}

void import_path(const wchar_t *path) {
    static int busy;
    if (!path || !*path || busy) return;
    busy = 1;
    char *text = NULL;
    char link[4096] = {0}, name[256] = {0};
    LoftParsed ps[LOFT_PROFILES + 1] = {0};
    const char *error = "import.body";
    if (wcsstr(path, L"://")) {
        if (!narrow(path, link, sizeof link)) goto done;
        text = link;
    } else {
        const wchar_t *base = wcsrchr(path, L'\\');
        if (!narrow(base ? base+1 : path, name, sizeof name)) goto done;
        text = file_read(path);
        if (!text || !utf8(text)) goto done;
    }
    int n = loft_parse_share(text, name, ps, ARRAYSIZE(ps));
    if (n <= 0) goto done;
    n = filter_import(ps, n);
    if (n < 0) { error = "store.key_error"; goto done; }
    if (!n) { error = "import.duplicate"; goto done; }
    if (n > LOFT_PROFILES - g.nprof) { error = "profiles.full"; goto done; }
    error = NULL;
    if (!confirm_import(ps, n)) goto done;
    if (!add_batch(ps, n, 0)) { error = "save.error"; goto done; }
    if (chrome_find(WK_FIRST)) ShowWindow(chrome_find(WK_FIRST), SW_HIDE);
    open_main();
    redraw_all();
done:
    if (text && text != link) { loft_wipe(text, strlen(text)); free(text); }
    loft_wipe(link, sizeof link);
    loft_wipe(ps, sizeof ps);
    if (error) ui_error(NULL, error);
    busy = 0;
}

/* import_dialog shows the standard Open File dialog and imports the chosen
   file. */
void import_dialog(HWND owner) {
    wchar_t file[MAX_PATH];
    OPENFILENAMEW ofn;
    file[0] = 0;
    memset(&ofn, 0, sizeof ofn);
    ofn.lStructSize = sizeof ofn;
    ofn.hwndOwner = owner;
    ofn.lpstrFilter = L"Loft\0*.loft;*.yaml;*.yml;*.vpn;*.bat\0All\0*.*\0";
    ofn.lpstrFile = file;
    ofn.nMaxFile = MAX_PATH;
    ofn.Flags = OFN_FILEMUSTEXIST | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR;
    if (GetOpenFileNameW(&ofn)) import_path(file);
}

/* export_profile saves profile idx as a .loft file. The exported file
   contains the key, so the user must first confirm a warning. The YAML
   buffer is wiped after writing because it held the key. */
void export_profile(HWND owner, int idx) {
    wchar_t file[MAX_PATH], msg[640], title[128], wname[160];
    char name[160];
    char *yaml;
    OPENFILENAMEW ofn;
    if (idx < 0 || idx >= g.nprof) return;
    widen(loft_t("export.warn"), msg, 640);
    widen(loft_t("export.title"), title, 128);
    if (MessageBoxW(owner, msg, title, MB_OKCANCEL | MB_ICONWARNING) != IDOK) return;
    snprintf(name, sizeof name, "%s.loft", g.prof[idx].name[0] ? g.prof[idx].name : g.prof[idx].id);
    widen(name, wname, 160);
    file[0] = 0;
    wcsncpy(file, wname, MAX_PATH - 1);
    file[MAX_PATH - 1] = 0;
    memset(&ofn, 0, sizeof ofn);
    ofn.lStructSize = sizeof ofn;
    ofn.hwndOwner = owner;
    ofn.lpstrFilter = L"Loft (*.loft)\0*.loft\0All\0*.*\0";
    ofn.lpstrFile = file;
    ofn.nMaxFile = MAX_PATH;
    ofn.Flags = OFN_OVERWRITEPROMPT | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR;
    ofn.lpstrDefExt = L"loft";
    if (!GetSaveFileNameW(&ofn)) return;
    yaml = (char *)malloc(16384);
    if (!yaml) return;
    char key[LOFT_KEY] = {0};
    int loaded = key_load(g.prof[idx].id, key, sizeof key);
    int ok = loaded && loft_profile_yaml(&g.prof[idx], key, yaml, 16384) && file_write(file, yaml);
    loft_wipe(key, sizeof key);
    loft_wipe(yaml, 16384);
    if (!ok) ui_error(owner, loaded ? "save.error" : "store.key_error");
    free(yaml);
}
