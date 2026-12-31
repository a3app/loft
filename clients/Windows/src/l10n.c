/* Windows client, portable core (also built into the host tests): UI strings
   in ten languages. Keeps the Windows-specific pack and the shared macOS pack
   per language and looks a key up through both, falling back to English.
   win/app.c loads the pack files; json.c parses them. */
#include "l10n.h"

#include "json.h"
#include "util.h"

#include <stdio.h>
#include <string.h>

/* Supported languages: ISO code and the name written in that language, as
   shown in the language picker. The index into these arrays is the language id
   used everywhere else in this file. */
static const char *codes[LOFT_LANGS] = {"en", "fr", "de", "it", "pt", "ru", "vi", "zh", "ja", "ko"};
static const char *natives[LOFT_LANGS] = {
    "English", "Français", "Deutsch", "Italiano", "Português",
    "Русский", "Tiếng Việt", "中文", "日本語", "한국어"};

/* Loaded string packs per language: mac holds the shared texts of the macOS
   client (L10N_PACKS), win holds Windows-only texts (WIN_PACKS). cur is the
   language in use. */
static LoftStrMap mac[LOFT_LANGS];
static LoftStrMap win[LOFT_LANGS];
enum { ENGLISH = 0 };
static int cur = ENGLISH;

/* loft_lang_code returns the ISO code of language i ("en" when out of range). */
const char *loft_lang_code(int i) {
    if (i < 0 || i >= LOFT_LANGS) return codes[ENGLISH];
    return codes[i];
}

/* loft_lang_native returns the native name of language i for the picker. */
const char *loft_lang_native(int i) {
    if (i < 0 || i >= LOFT_LANGS) return natives[ENGLISH];
    return natives[i];
}

/* loft_lang_index maps an ISO code (any case) to a language id, or -1. */
int loft_lang_index(const char *code) {
    int i;
    for (i = 0; i < LOFT_LANGS; i++) {
        if (loft_strieq(code, codes[i])) return i;
    }
    return -1;
}

/* loft_l10n_reset frees all loaded packs and goes back to English. */
void loft_l10n_reset(void) {
    int i;
    for (i = 0; i < LOFT_LANGS; i++) {
        loft_map_free(&mac[i]);
        loft_map_free(&win[i]);
    }
    cur = ENGLISH;
}

/* A failed parse can leave a partly populated map. Only publish complete,
   nonempty packs, including when a translation is being replaced. */
static int load_pack(LoftStrMap *maps, const char *name, const char *code, const char *text) {
    int i = loft_lang_index(code);
    LoftStrMap pack = {0};
    if (i < 0 || !text || !loft_map_pack(&pack, text, name, codes[i]) || !pack.n) {
        loft_map_free(&pack);
        return 0;
    }
    loft_map_free(&maps[i]);
    maps[i] = pack;
    return 1;
}

int loft_l10n_add_macos(const char *code, const char *text) {
    return load_pack(mac, "L10N_PACKS", code, text);
}

int loft_l10n_add_win(const char *code, const char *text) {
    return load_pack(win, "WIN_PACKS", code, text);
}

/* Windows overrides alone do not make a language available. */
int loft_lang_available(int i) {
    return i >= 0 && i < LOFT_LANGS && mac[i].n > 0;
}

void loft_l10n_set(const char *code) {
    int i = loft_lang_index(code);
    cur = loft_lang_available(i) ? i : ENGLISH;
}

const char *loft_l10n_lang(void) { return codes[cur]; }

/* Prefer a Windows-specific term to a macOS one, even when only English
   has the Windows term. Try the dotted spelling before returning the key. */
static const char *lookup(const char *key) {
    const char *s = loft_map_get(&win[cur], key);
    if (!s && cur != ENGLISH) s = loft_map_get(&win[ENGLISH], key);
    if (!s) s = loft_map_get(&mac[cur], key);
    if (!s && cur != ENGLISH) s = loft_map_get(&mac[ENGLISH], key);
    return s;
}

const char *loft_t(const char *key) {
    const char *s;
    if (!key) return "";
    s = lookup(key);
    if (!s && strchr(key, '_')) {
        char dotted[128];
        size_t i;
        loft_strlcpy(dotted, sizeof dotted, key);
        for (i = 0; dotted[i]; i++)
            if (dotted[i] == '_') dotted[i] = '.';
        s = lookup(dotted);
    }
    return s ? s : key;
}

/* Match the Mac client's decimal bit rates and binary byte rates. Scale
   each direction separately so a small reply stays visible during upload. */
static void format_rate(char *dst, size_t n, long long bytes, int bits) {
    double base = bits ? 1000.0 : 1024.0;
    double rate = bytes > 0 ? (double)bytes : 0.0;
    if (bits) rate *= 8.0;
    if (rate < base) {
        snprintf(dst, n, "%.0f %s", rate, loft_t(bits ? "u_bit" : "u_b"));
    } else {
        rate /= base;
        if (rate < base - 0.5)
            snprintf(dst, n, "%.*f %s", rate < 10, rate, loft_t(bits ? "u_kbit" : "u_kb"));
        else
            snprintf(dst, n, "%.1f %s", rate / base, loft_t(bits ? "u_mbit" : "u_mb"));
    }
}

void loft_format_rates(char *dst, size_t n, long long up, long long down, int bits) {
    char sent[64], received[64];
    format_rate(sent, sizeof sent, up, bits);
    format_rate(received, sizeof received, down, bits);
    snprintf(dst, n, "↑ %s    ↓ %s", sent, received);
}

/* loft_tf translates key and puts arg in place of the first %d or %@ in the
   text (%@ is the macOS placeholder). The result goes into dst of size n. */
void loft_tf(char *dst, size_t n, const char *key, const char *arg) {
    const char *s = loft_t(key);
    const char *hit;
    size_t i = 0;
    if (!dst || n == 0) return;
    if (!arg) arg = "";
    hit = strstr(s, "%d");
    if (!hit) hit = strstr(s, "%@");
    if (!hit) {
        loft_strlcpy(dst, n, s);
        return;
    }
    while (s < hit && i + 1 < n) dst[i++] = *s++;
    s += 2;
    int empty = !*arg;
    while (*arg && i + 1 < n) dst[i++] = *arg++;
    /* The shared packs spell a literal percent as %% after %d. Omit
       the unit as well when the server did not supply a content length. */
    if (s[0] == '%' && s[1] == '%') s += empty ? 2 : 1;
    while (*s && i + 1 < n) dst[i++] = *s++;
    dst[i] = 0;
}

