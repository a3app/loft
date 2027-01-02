/* Host-side checks for the pieces that do not need Windows: the portable
   core in src/ (version compare, translations, profiles, share links,
   STATUS lines from loft-core, prefs, split routes, quoting). Built and run
   with the host clang by "make test", so no Windows machine is needed. */
#include "l10n.h"
#include "profile.h"
#include "routes.h"
#include "tunnel.h"
#include "share.h"
#include "util.h"
#include "update_view.h"

#include <limits.h>
#include <stdio.h>
#include <string.h>

/* failed counts failed checks; main returns non-zero when it is above 0. */
static int failed;

/* expect records one check: when cond is false it prints msg and counts a
   failure, but keeps running so one run shows every broken check. */
static void expect(int cond, const char *msg) {
    if (!cond) {
        fprintf(stderr, "fail: %s\n", msg);
        failed++;
    }
}

/* test_semver pins down version comparison for the update check: a "v"
   prefix is ignored and a missing part counts as zero. */
static void test_semver(void) {
    expect(loft_newer("1.2.0", "1.1.9"), "newer minor");
    expect(!loft_newer("v1.0.0", "1.0.0"), "same");
    expect(loft_newer("1.0.3", "1.0"), "missing part");
    expect(!loft_newer("0.9.0", "1.0.0"), "older");
}

/* test_l10n checks how texts are merged: the Windows pack wins over the
   macOS pack for the same key, a missing translation falls back to English,
   an unknown language uses English, and an unknown key shows the key. */
static void test_l10n(void) {
    const char *win =
        "var WIN_PACKS = {};\n"
        "WIN_PACKS[\"en\"] = { \"login\": \"Start with Windows\", \"dock\": \"Taskbar button\" };\n"
        "WIN_PACKS[\"ru\"] = { \"login\": \"Запускать вместе с Windows\" };\n";
    const char *mac =
        "L10N_PACKS[\"en\"] = { \"login\": \"Open at login\", \"connect\": \"Connect\" };\n"
        "L10N_PACKS[\"ru\"] = { \"login\": \"Вход\", \"connect\": \"Подключить\" };\n";
    loft_l10n_reset();
    expect(loft_l10n_add_win("en", win), "win en");
    expect(loft_l10n_add_win("ru", win), "win ru");
    expect(loft_l10n_add_macos("en", mac), "mac en");
    expect(loft_streq(loft_l10n_lang(), "en"), "default English");
    expect(loft_streq(loft_lang_code(-1), "en") && loft_streq(loft_lang_native(-1), "English"), "invalid index");
    expect(!loft_lang_available(loft_lang_index("ru")), "Windows overrides alone are insufficient");
    loft_l10n_set("ru");
    expect(loft_streq(loft_l10n_lang(), "en") && loft_streq(loft_t("login"), "Start with Windows"), "missing pack");
    expect(!loft_l10n_add_macos("ru", "L10N_PACKS[\"ru\"] = {};"), "empty pack");
    expect(!loft_l10n_add_macos("ru", "L10N_PACKS[\"ru\"] = {\"connect\":\"bad\", bad};"), "broken pack");
    expect(!loft_lang_available(loft_lang_index("ru")), "discard partial parse");
    expect(loft_l10n_add_macos("ru", mac), "mac ru");
    loft_l10n_set("ru");
    expect(loft_streq(loft_t("login"), "Запускать вместе с Windows"), "ru win wins");
    expect(loft_streq(loft_t("dock"), "Taskbar button"), "win en fallback");
    expect(loft_streq(loft_t("connect"), "Подключить"), "macos ru");
    expect(loft_l10n_add_macos("de", "L10N_PACKS[\"de\"] = {\"one\":\"eins\"};"), "partial translation");
    loft_l10n_set("DE");
    expect(loft_streq(loft_l10n_lang(), "de") && loft_streq(loft_t("one"), "eins"), "known language");
    expect(loft_streq(loft_t("connect"), "Connect"), "English for an untranslated key");
    loft_l10n_set("xx");
    expect(loft_streq(loft_l10n_lang(), "en"), "unsupported language");
    expect(loft_streq(loft_t("login"), "Start with Windows"), "unknown lang uses en win");
    expect(loft_streq(loft_t("missing"), "missing"), "key itself");
    loft_l10n_reset();
}

static void test_update_view(void) {
    char label[256];
    UpdateView v = {0};
    update_label(&v, label, sizeof label);
    expect(loft_streq(label, loft_t("upd_check")), "initial check");
    expect(!update_begin(&v, 0, 1), "no install without an offer");
    expect(update_begin(&v, 0, 0) && !update_begin(&v, 0, 0), "single check");
    expect(!update_result(&v, UV_CURRENT, NULL, 1) && v.phase == UV_CURRENT, "current inline");
    expect(update_begin(&v, 0, 0), "check again");
    expect(!update_result(&v, UV_AVAILABLE, "v1.2.345", 1), "manual offer stays inline");
    update_label(&v, label, sizeof label);
    expect(strstr(label, "1.2.345") && !strstr(label, "%@"), "localized install version");
    expect(update_begin(&v, 0, 1) && !update_begin(&v, 0, 1) && !update_begin(&v, 0, 0), "single install");
    v.percent = 42;
    update_about_open(&v);
    update_label(&v, label, sizeof label);
    expect(strstr(label, "42%") && !strstr(label, "%%"), "progress survives reopen");
    v.percent = -1;
    update_label(&v, label, sizeof label);
    expect(!strchr(label, '%'), "unknown size");
    update_result(&v, UV_CHECKSUM, NULL, 1);
    expect(loft_streq(update_error_key(&v), "upd_err_sum") &&
           loft_streq(v.version, "1.2.345") && update_begin(&v, 0, 1), "retry exact offer");
    update_result(&v, UV_NETWORK, NULL, 1);
    update_about_open(&v);
    expect(v.phase == UV_IDLE && !v.version[0], "fresh About after error");
    expect(update_begin(&v, 1, 0) && update_result(&v, UV_AVAILABLE, "v2", 1), "launch offer");
    expect(update_begin(&v, 1, 0) && !update_result(&v, UV_AVAILABLE, "v2", 0) &&
           v.phase == UV_IDLE, "launch check disabled while pending");
    expect(update_begin(&v, 1, 0), "pending check");
    update_about_open(&v);
    expect(!update_result(&v, UV_AVAILABLE, "v2", 1) && v.phase == UV_AVAILABLE, "About takes over check");
}

static void test_rates(void) {
    char line[144];
    loft_l10n_set("en");
    loft_format_rates(line, sizeof line, 0, 1, 1);
    expect(loft_streq(line, "↑ 0 bit/s    ↓ 8 bit/s"), "idle vs small download");
    loft_format_rates(line, sizeof line, 124, 125, 1);
    expect(loft_streq(line, "↑ 992 bit/s    ↓ 1.0 kbps"), "decimal bit threshold");
    loft_format_rates(line, sizeof line, 65536, 125000, 1);
    expect(loft_streq(line, "↑ 524 kbps    ↓ 1.0 Mbit/s"), "independent bit units");
    loft_format_rates(line, sizeof line, 1023, 1024, 0);
    expect(loft_streq(line, "↑ 1023 B/s    ↓ 1.0 kB/s"), "binary byte threshold");
    loft_format_rates(line, sizeof line, 1536, 1048576, 0);
    expect(loft_streq(line, "↑ 1.5 kB/s    ↓ 1.0 MB/s"), "independent byte units");
    loft_format_rates(line, sizeof line, LLONG_MAX, -1, 1);
    expect(!strchr(line, '-') && strstr(line, "Mbit/s    ↓ 0 bit/s"), "rate bounds");
    loft_l10n_set("ru");
    loft_format_rates(line, sizeof line, 20, 242750, 1);
    expect(loft_streq(line, "↑ 160 бит/с    ↓ 1.9 Мбит/с"), "localized Win7 rates");
}

/* Exercise the actual resource inputs with no external language installed,
   then verify every language shipped alongside the executable. */
static void test_packs(void) {
    char text[65536], path[128];
    int i;
    for (i = -1; i < LOFT_LANGS; i++) {
        const char *code = loft_lang_code(i);
        FILE *file;
        size_t n;
        if (i < 0) snprintf(path, sizeof path, "design/lang/win.lang");
        else snprintf(path, sizeof path, "../macOS/lang/%s.lang", code);
        file = fopen(path, "rb");
        expect(file != NULL, path);
        if (!file) continue;
        n = fread(text, 1, sizeof text - 1, file);
        expect(feof(file), "language pack size");
        fclose(file);
        text[n] = 0;
        if (i < 0) {
            for (int j = 0; j < LOFT_LANGS; j++)
                expect(loft_l10n_add_win(loft_lang_code(j), text), "embedded Windows strings");
            continue;
        }
        expect(loft_l10n_add_macos(code, text), path);
        expect(loft_lang_available(i), code);
        if (i == 0) {
            loft_l10n_set("ru");
            expect(loft_streq(loft_l10n_lang(), "en"), "English when lang/ is missing");
            expect(loft_streq(loft_t("settings"), "Settings"), "built-in shared string");
            expect(loft_streq(loft_t("login"), "Start with Windows"), "built-in Windows string");
        }
    }
    test_rates();
    loft_l10n_set("ru");
    expect(loft_streq(loft_t("settings"), "Настройки"), "restored external translation");
    expect(loft_streq(loft_t("appearance.system"), "Системное"), "appearance menu");
    for (i = 0; i < LOFT_LANGS; i++) {
        loft_l10n_set(loft_lang_code(i));
        expect(strchr(loft_t("blurb"), '\n') != NULL, "About uses the shared two-line description");
        test_update_view();
    }
    loft_l10n_reset();
}

/* test_profile parses a loft-core YAML config into a profile and checks
   that the stored YAML never contains the key, the export does, the
   loft-core argument list uses a pipe, and wiping clears the key. */
static void test_profile(void) {
    const char *yaml =
        "name: Office\n"
        "token: \"lt_abc\"\n"
        "edge: \"https://cdn.example\"\n"
        "fronts: [get, ws]\n"
        "listen:\n"
        "  socks5: \"127.0.0.1:1080\"\n"
        "  tun: auto\n"
        "mux: true\n"
        "outbounds:\n"
        "  - name: Office\n"
        "    type: get\n"
        "    url: \"https://node.example:444\"\n"
        "    path: \"/static/v3/build\"\n"
        "    cdn: yandex\n";
    LoftParsed p[4];
    char out[2048];
    LoftArgv argv;
    int n = loft_parse_blob(yaml, "office", p, 4);
    expect(n == 1, "one profile");
    expect(loft_streq(p[0].key, "lt_abc"), "token");
    expect(loft_streq(p[0].p.url, "https://node.example:444"), "url");
    expect(loft_streq(p[0].p.kind, "get"), "kind");
    expect(loft_streq(p[0].p.path, "/static/v3/build"), "path");
    expect(loft_streq(p[0].p.cdn, "yandex"), "cdn");
    expect(p[0].p.tun == 1, "tun");
    expect(strstr(p[0].p.fronts, "get") && strstr(p[0].p.fronts, "ws"), "fronts");
    expect(loft_profile_yaml(&p[0].p, 0, out, sizeof out), "yaml");
    expect(!strstr(out, "lt_abc"), "stored yaml has no key");
    expect(strstr(out, "name: \"Office\"") != 0, "name quoted");
    expect(loft_profile_yaml(&p[0].p, p[0].key, out, sizeof out), "export");
    expect(strstr(out, "lt_abc") != 0, "export has the key");
    expect(loft_build_argv(&argv, NULL, &p[0].p, "127.0.0.1:1080",
                           "\\\\.\\pipe\\loft-tun", "C:\\s\\id") > 4, "argv");
    expect(loft_streq(argv.store[0], "loft-core.exe"), "core executable");
    expect(loft_streq(argv.store[1], "-token-stdin"), "argv token pipe");
    for (int i = 0; i < argv.n; i++) expect(!strstr(argv.store[i], "lt_abc"), "no key on command line");
    loft_wipe(p[0].key, sizeof p[0].key);
    expect(p[0].key[0] == 0, "wiped");
}

static void test_roundtrip(void) {
    const char *kinds[] = {"get","ws","h2","h3","quic","l3","vless","trojan","sstp"};
    for (int i = 0; i < 9; i++) {
        LoftProfile p;
        LoftParsed copy;
        char yaml[16384];
        loft_profile_clear(&p);
        strcpy(p.kind, kinds[i]);
        strcpy(p.name, "Работа");
        strcpy(p.url, "https://example.org");
        strcpy(p.path, "/test");
        expect(loft_profile_yaml(&p, NULL, yaml, sizeof yaml), "serialize profile");
        expect(loft_parse_blob(yaml, NULL, &copy, 1) == 1, "read stored profile");
        expect(!strcmp(copy.p.kind, kinds[i]), "retain selected transport");
        expect(!strcmp(copy.p.name, p.name), "retain name");
        if (strcmp(kinds[i], "quic")) expect(!strcmp(copy.p.path, p.path), "retain path");
    }
    LoftParsed copy;
    expect(loft_parse_blob("kind: ws\noutbounds:\n  - type: get\n    url: example\n",
                           NULL, &copy, 1) && !strcmp(copy.p.kind, "ws"), "explicit type wins");
}

/* test_share checks share links: a loft:// link with key, name, type and
   public key; a loft:// link listing several fronts; and a vless:// link. */
static void test_share(void) {
    LoftParsed p[4];
    int n = loft_parse_share("loft://lt_abc@cdn.example:444/static/v3/build?type=get&pbk=abcd#Office", "f", p, 4);
    expect(n == 1, "loft link");
    expect(loft_streq(p[0].key, "lt_abc"), "link key");
    expect(loft_streq(p[0].p.name, "Office"), "fragment name");
    expect(loft_streq(p[0].p.kind, "get"), "type");
    expect(strstr(p[0].p.url, "cdn.example:444") != 0, "host port");
    expect(loft_streq(p[0].p.mask_pub, "abcd"), "pbk");
    n = loft_parse_share("loft://lt_abc@cdn.example?get=/g&ws=/w&quic#Lab", "f", p, 4);
    expect(n == 1 && strstr(p[0].p.fronts, "quic") && strstr(p[0].p.fronts, "ws"), "listed fronts");
    n = loft_parse_share("vless://11111111-1111-1111-1111-111111111111@ex.com:443#Home", "f", p, 4);
    expect(n == 1 && loft_streq(p[0].p.kind, "vless"), "vless kind");
    expect(loft_streq(p[0].p.name, "Home"), "vless name");
}

static void test_import_regressions(void) {
    const char *member_kinds[] = {"loft-vless", "loft-trojan", "loft-ss"};
    /* A member token includes the outer link, which can carry two long
       hostnames. Exercise import, protected storage and export past 511 bytes. */
    char member_token[1200] = "lm1.lt_";
    memset(member_token + 7, 'a', 48);
    member_token[55] = '.';
    memset(member_token + 56, 'b', sizeof member_token - 57);
    for (int i = 0; i < 3; i++) {
        char link[1536], file[4096];
        LoftParsed profile = {0}, parsed = {0};
        snprintf(link, sizeof link, "loft://%s@loft.test:4433/?type=%s#Member", member_token, member_kinds[i]);
        expect(loft_parse_share(link, NULL, &profile, 1) == 1 &&
               !strcmp(profile.p.kind, member_kinds[i]) && !strcmp(profile.key, member_token) &&
               !strstr(profile.p.url, "lm1."), "member link protected");
        expect(loft_profile_yaml(&profile.p, NULL, file, sizeof file) &&
               !strstr(file, "lm1."), "stored member profile has no secret");
        expect(loft_profile_yaml(&profile.p, profile.key, file, sizeof file) &&
               loft_parse_share(file, NULL, &parsed, 1) == 1 && !strcmp(parsed.p.kind, member_kinds[i]) &&
               !strcmp(parsed.key, profile.key), "member file roundtrip");
    }
    LoftParsed p[4], saved;
    char yaml[16384];
    const char *profiles =
        "connections:\n"
        "  - name: Home\n    kind: loft\n    token: abc\n"
        "    fronts:\n      - get\n      - ws\n"
        "    outbounds:\n      - path: /special\n        url: https://one.example\n        type: get\n"
        "  - name: Office\n    kind: sstp\n    password: secret\n"
        "    outbounds:\n      - type: sstp\n        url: https://two.example\n"
        "  - name: Travel\n    kind: vless\n    outbounds:\n"
        "      - type: vless\n        url: vless://demo-uuid@three.example:443?security=tls\n"
        "  - name: Edge\n    kind: trojan\n    password: pass\n    outbounds:\n"
        "      - type: trojan\n        url: trojan://pass@four.example\n";
    expect(loft_parse_share(profiles, NULL, p, 4) == 4, "nested profile boundaries");
    expect(!strcmp(p[0].p.fronts, "get,ws") && !strcmp(p[0].p.path, "/special"), "panel GET and block fronts");
    expect(!strcmp(p[1].key, "secret") && !strcmp(p[2].key, "demo-uuid") &&
           !strcmp(p[3].key, "pass") && !strchr(p[2].p.url, '@'), "independent credentials");
    expect(!loft_parse_share(profiles, NULL, p, 3), "reject oversized batch");
    const char *links[] = {"sstp://alice:abc%2Bdef@node.test", "trojan://abc+def@node.test",
                           "vless://abc%2Bdef@node.test:443?security=tls"};
    for (unsigned i = 0; i < 3; i++) {
        expect(loft_parse_share(links[i], NULL, p, 1) == 1 && !strcmp(p->key, "abc+def"), "decode userinfo once");
        expect(!strchr(p->p.url, '@') && loft_profile_yaml(&p->p, NULL, yaml, sizeof yaml) &&
               !strstr(yaml, "abc"), "no embedded credentials in stored profile");
        expect(loft_profile_yaml(&p->p, "replaced", yaml, sizeof yaml) &&
               loft_parse_share(yaml, NULL, &saved, 1) && !strcmp(saved.key, "replaced") &&
               !strcmp(saved.p.url, p->p.url) && !saved.p.fronts[0], "export only the new key");
    }
    expect(loft_parse_share("loft://a+b@example.test:80/odd#Home+Office", NULL, p, 1)
           && !strcmp(p->p.path, "/odd") && !strcmp(p->p.name, "Home Office")
           && !strcmp(p->key, "a+b") && !strcmp(p->p.url, "https://example.test:80"), "literal plus, port, fragment");
    expect(loft_parse_share("loft://k@one.test?get=/g&ws=/w&h2=/h&h3=/3&quic", NULL, p, 1)
        && loft_profile_yaml(&p->p, NULL, yaml, sizeof yaml) && loft_parse_blob(yaml, NULL, &saved, 1) &&
        !strcmp(saved.p.ws_path, "/w") && !strcmp(saved.p.h2_path, "/h") &&
        !strcmp(saved.p.h3_path, "/3") && !strcmp(saved.p.path, "/g") && saved.p.quic, "all transport paths");
    expect(loft_parse_share("loft://k@one.test?ws=/socket", NULL, p, 1)
        && loft_profile_yaml(&p->p, NULL, yaml, sizeof yaml) && loft_parse_blob(yaml, NULL, &saved, 1)
        && !strcmp(saved.p.fronts, "ws") && !strcmp(saved.p.kind, "ws") && !strcmp(saved.p.ws_path, "/socket"),
        "WS-only profile remains WS");
    expect(loft_parse_share("loft://k@one.test/socket?type=ws", NULL, p, 1) &&
           !strcmp(p->p.ws_path, "/socket"), "typed link path");
    expect(loft_parse_blob("url: example\nfronts: [\"get\", 'ws']\n", NULL, p, 1) &&
           !strcmp(p->p.fronts, "get,ws"), "quoted list");
    const char *invalid[] = {
        "loft://x@one.test\nloft://bad\nloft://y@two.test", "loft://k@host?type=bogus",
        "trojan://pass@", "loft://k@host:99999", "loft://%00@host", "loft://k@host?ws=%xy",
        "url: http://test\nlisten:\n  socks5: 0.0.0.0:1080\n", "kind: bogus\nurl: test",
        "kind: trojan\npassword: new\nurl: trojan://old@host", "token: key\n", "loft://k@host?get=/a&get=/b",
        "kind: get\nurl: https://test\nfronts: [get, vless]\n"
    };
    for (unsigned i = 0; i < sizeof invalid / sizeof invalid[0]; i++)
        expect(!loft_parse_share(invalid[i], NULL, p, 4), "reject malformed input with no partial result");
    snprintf(yaml, sizeof yaml, "url: https://host\ntoken: %0*d\n", LOFT_KEY-1, 1);
    expect(loft_parse_share(yaml, NULL, p, 1) == 1 && strlen(p->key) == LOFT_KEY-1 &&
           p->key[LOFT_KEY-2] == '1', "maximum length key roundtrip");
    snprintf(yaml, sizeof yaml, "url: https://host\ntoken: %0*d\n", LOFT_KEY, 1);
    expect(!loft_parse_share(yaml, NULL, p, 1), "oversized key must never be truncated");
}

/* test_status parses a loft-core STATUS line; msg is the last field and
   keeps its spaces. */
static void test_status(void) {
    LoftStatus st;
    expect(loft_parse_status("STATUS state=on ip=10.8.0.2 gw=10.8.0.1 tun=1 dns=10.8.0.1 mtu=1280 up=10 down=20 front=get msg=hello there", &st), "status");
    expect(loft_streq(st.state, "on") && loft_streq(st.ip, "10.8.0.2"), "fields");
    expect(loft_streq(st.msg, "hello there"), "msg keeps spaces");
    expect(st.up == 10 && st.down == 20 && st.mtu == 1280, "numbers");
    expect(loft_streq(st.front, "get"), "front");
    expect(!loft_parse_status("STATUS state=on mtu=oops msg=", &st), "invalid mtu");
    expect(!loft_parse_status("STATUS state=on tun=12345678 msg=", &st), "truncated tun");
}

/* test_prefs loads prefs YAML (keys not given keep their defaults) and
   saves it back. */
static void test_prefs(void) {
    LoftPrefs p;
    char buf[1024];
    loft_prefs_load(&p, NULL);
    expect(loft_streq(p.lang, "en"), "new profile language");
    loft_prefs_load(&p, "lang: en\nhold: true\nsocks_port: 1088\ntaskbar: never\nassoc_file: false\n");
    expect(loft_streq(p.lang, "en") && p.hold == 1 && p.socks_port == 1088, "prefs");
    expect(loft_streq(p.taskbar, "never") && p.assoc_file == 0 && p.assoc_link == 1, "defaults stay");
    expect(loft_prefs_save(&p, buf, sizeof buf) && strstr(buf, "lang: en") != 0, "save");
    expect(loft_prefs_load(&p, buf) && p.hold && p.socks_port == 1088, "preference round-trip");
    expect(!loft_prefs_load(&p, "auto: true\nsocks_port: 80oops\n") && !p.auto_connect, "discard partial prefs");
    expect(!loft_prefs_load(&p, "auto: false\nauto: true\n") && !p.auto_connect, "ambiguous preference");
    expect(!p.native_ui, "Loft styling for legacy settings");
    expect(loft_prefs_load(&p, "native_ui: true\nsimple: false\n") && p.native_ui && !p.simple,
           "light appearance independent of simple mode");
    expect(loft_prefs_save(&p, buf, sizeof buf) && loft_prefs_load(&p, buf) && p.native_ui && !p.simple,
           "system appearance round-trip");
    expect(!loft_prefs_load(&p, "native_ui: false\nnative_ui: true\n"), "duplicate theme");
    expect(!loft_prefs_load(&p, "hold: unknown\n"), "invalid hold state");
}

static int path_to(const TunnelConfig *c, uint32_t ip) {
    int bits = -1, via = -1;
    for (unsigned i = 0; i < c->count; i++) {
        const TunnelRoute *r = &c->routes[i];
        uint32_t mask = r->prefix ? UINT32_MAX << (32 - r->prefix) : 0;
        if ((ip & mask) == r->ip && bits < (int)r->prefix) {
            bits = r->prefix;
            via = r->via;
        }
    }
    return via;
}

static void test_split_policy(void) {
    LoftRoutes r;
    LoftPrefs p = {.split = 1};
    TunnelConfig c;
    char data[4096], dns[TC_DNS];
    const char *multi = "set: test\nname: test\nzone: global\nsrc: me\n"
                        "cidr: 192.0.2.0/24\ncidr: 198.51.100.0/24\n\n";
    expect(loft_routes_load(&r, multi) && r.ns == 2, "multiple networks per service");
    expect(loft_routes_save(&r, data, sizeof data) && strstr(data, multi) &&
           loft_routes_load(&r, data) && r.ns == 2, "round trip grouped networks");
    expect(!loft_routes_load(&r, "set: x\ncidr: 0.0.0.0/0\n") && r.ns == 2, "reject zero without data loss");
    expect(!loft_routes_add(&r, "global", "x", "0.0.0.0/0", "me"), "default is a preference");
    loft_routes_default(&r);
    expect(loft_routes_add(&r, "local", "manual", "198.51.100.9/24", "me"), "manual");
    expect(loft_routes_add(&r, "global", "skip", "203.0.113.0/24", "ignore"), "ignore");
    expect(loft_routes_import_bat(&r, "global",
            "route ADD 198.51.100.0 MASK 255.255.255.0 rem A\n"
            "route ADD 203.0.113.128 MASK 255.255.255.128 rem B\n"
            "route ADD 172.16.0.0 MASK 255.255.0.0 rem C\n"), "refresh");
    expect(tunnel_config(&c, "10.4.0.2", "10.4.0.1", "", "192.0.2.53", 0, &p, &r), "split plan");
    expect(path_to(&c, 0xc6336409) == TC_DIRECT && path_to(&c, 0xcb0071fe) == -1 &&
           path_to(&c, 0xac100002) == TC_VIA, "manual priority, contained ignore and repo");
    expect(path_to(&c, 0xc0000235) == TC_VIA && path_to(&c, 0x0a040003) == -1,
           "DNS pinned and no fabricated /24");
    expect(loft_routes_add(&r, "local", "local", "10.0.0.0/8", "me") &&
           loft_routes_add(&r, "local", "gateway", "10.4.0.1/32", "me"), "overlapping rules");
    p.defroute = 1;
    expect(tunnel_config(&c, "10.4.0.2/29", "10.4.0.1", "", "10.4.0.1", 0, &p, &r), "full plan");
    expect(path_to(&c, 0x0a040001) == TC_VIA && path_to(&c, 0x0a040003) == TC_VIA &&
           path_to(&c, 0x0a040009) == TC_DIRECT && path_to(&c, 0xc0000235) == TC_VIA, "protected /29 and gateway");
    expect(tc_dns(dns, sizeof dns, " 192.0.2.53, ::1 192.0.2.53, 2001:db8::1,192.0.2.54 ") == 1 &&
           !strcmp(dns, "192.0.2.53,192.0.2.54"), "mixed DNS normalized and deduplicated");
    expect(tc_dns(dns, sizeof dns, "2001:db8::53") == -1, "IPv6 only");
    const char *bad[] = {"10.0.0.1,", "10.0.0.1,,10.0.0.2", "0.0.0.0", "192.0.2.1,::::",
                         "10.0.0.1,garbage::", "256.0.0.0", "2001::1::1", "224.1.1.1"};
    for (size_t i = 0; i < sizeof bad / sizeof *bad; i++)
        expect(tc_dns(dns, sizeof dns, bad[i]) == 0, "reject invalid DNS");
    LoftParsed profile;
    expect(loft_parse_blob("url: https://example.net\n", "", &profile, 1) == 1 &&
           profile.p.dns_system, "legacy server DNS default");
    profile.p.dns_system = 0;
    expect(loft_profile_yaml(&profile.p, NULL, data, sizeof data) &&
           loft_parse_blob(data, "", &profile, 1) == 1 && !profile.p.dns_system, "system DNS persists");
}

/* test_routes loads split-routing zones and sets from routes.txt text, adds
   a set and saves the result. */
static void test_routes(void) {
    LoftRoutes r;
    char buf[2048];
    const char *text =
        "zone: local\nname: Local\nbuiltin: true\ndef: false\nrepo:\nauto: true\n\n"
        "zone: global\nname: Global\nbuiltin: true\ndef: true\nrepo:\nauto: true\n\n"
        "set: lan\nname: LAN\nzone: local\nsrc: me\ncidr: 10.0.0.0/8\n";
    expect(loft_routes_load(&r, text), "load");
    expect(r.nz == 2 && r.ns == 1, "counts");
    expect(loft_streq(r.sets[0].cidr, "10.0.0.0/8") && loft_streq(r.sets[0].zone, "local"), "set");
    expect(!r.zones[0].def_via && r.zones[1].def_via, "def");
    expect(loft_routes_add(&r, "global", "YouTube", "142.250.0.0/16", "me"), "add");
    expect(loft_routes_import_bat(&r, "global", "route ADD 192.0.2.0 MASK 255.255.255.0 rem test"),
           "valid import");
    LoftRoutes before = r;
    const char *bad[] = {"", "no entries", "route add 10.1.1.0 mask 255.0.255.0",
                         "route ADD 1.2.3.4 MASK 255.255.255.255\nroute ADD 256.0.0.1 MASK 255.0.0.0"};
    for (int i = 0; i < 4; i++) {
        expect(!loft_routes_import_bat(&r, "global", bad[i]), "reject invalid import");
        expect(!memcmp(&r, &before, sizeof r), "retain previous routes");
    }
    expect(!loft_routes_add(&r, "global", "bad", "10.0.0.0/33", "me"), "reject invalid prefix");
    expect(!memcmp(&r, &before, sizeof r), "invalid edit has no effect");
    LoftRoutes full = r;
    full.ns = LOFT_SETS;
    expect(!loft_routes_import_bat(&full, "global",
            "route add 10.1.1.0 mask 255.255.255.0\nroute add 10.2.2.0 mask 255.255.255.0"),
            "reject partial import when full");
    expect(full.ns == LOFT_SETS && !memcmp(full.sets, r.sets, sizeof r.sets),
           "preserve all rows on overflow");
    expect(loft_routes_save(&r, buf, sizeof buf) && strstr(buf, "142.250.0.0/16") != 0, "save");

}

/* test_quote checks that YAML string quoting and unquoting round-trip an
   embedded quote. */
static void test_quote(void) {
    char b[64];
    loft_quote("a\"b", b, sizeof b);
    expect(loft_streq(b, "\"a\\\"b\""), "quote");
    loft_unquote(b);
    expect(loft_streq(b, "a\"b"), "unquote");
}

/* main runs every test and prints "ok" when all checks pass. */
int main(void) {
    test_semver();
    test_quote();
    test_l10n();
    test_packs();
    test_profile();
    test_roundtrip();
    test_share();
    test_import_regressions();
    test_status();
    test_prefs();
    test_routes();
    test_split_policy();
    if (failed) {
        fprintf(stderr, "%d failed\n", failed);
        return 1;
    }
    puts("Profiles, split CIDRs, manual priority, exclusions, mixed DNS and protected routes passed");
    return 0;
}
