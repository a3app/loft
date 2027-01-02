/* Shared URL validation for import, old local YAML and the profile editor. */
#include "share.h"
#include "util.h"
#include <ctype.h>
#include <stdio.h>
#include <string.h>

static int hexval(char c) {
    if (c >= '0' && c <= '9') return c - '0';
    if (c >= 'a' && c <= 'f') return c - 'a' + 10;
    if (c >= 'A' && c <= 'F') return c - 'A' + 10;
    return -1;
}

static int decode(const char *s, size_t n, char *dst, size_t cap, int query) {
    size_t w = 0;
    for (size_t i = 0; i < n; i++) {
        unsigned char c = s[i];
        if (c == '%') {
            if (i + 2 >= n) return 0;
            int a = hexval(s[i+1]), b = hexval(s[i+2]);
            if (a < 0 || b < 0) return 0;
            c = (unsigned char)(16*a + b);
            i += 2;
        } else if (query && c == '+') c = ' ';
        if (c < 32 || c == 127 || w + 1 >= cap) return 0;
        dst[w++] = (char)c;
    }
    dst[w] = 0;
    return 1;
}

static int port_valid(const char *s) {
    unsigned port = 0;
    while (*s) {
        if (!isdigit((unsigned char)*s)) return 0;
        port = 10*port + (*s++ - '0');
        if (port > 65535) return 0;
    }
    return port > 0;
}

static int authority(const char *s) {
    char host[256];
    size_t n = strcspn(s, "/?#");
    if (!n || n >= sizeof host) return 0;
    memcpy(host, s, n);
    host[n] = 0;
    if (*host == '[') {
        char *end = strchr(host, ']');
        if (!end || end <= host + 1 || (end[1] && (end[1] != ':' || !port_valid(end+2)))) return 0;
        *end = 0;
        return strchr(host, ':') && !host[1 + strspn(host+1, "0123456789abcdefABCDEF:.")];
    }
    char *port = strchr(host, ':');
    if (port) {
        *port++ = 0;
        if (!port_valid(port)) return 0;
    }
    if (!*host || *host == '.' || *host == '-' || strstr(host, "..")) return 0;
    for (const unsigned char *p = (unsigned char *)host; *p; p++)
        if (*p < 128 && !isalnum(*p) && !strchr(".-_", *p)) return 0;
    return 1;
}

static int endpoint(const char *url) {
    const char *scheme = strstr(url, "://");
    return !strpbrk(url, "\r\n\t \"\\") && authority(scheme ? scheme+3 : url);
}

/* Never persist userinfo. A conflicting, separately supplied credential
   must be resolved by the user, even for an old file written by Loft. */
static int extract(LoftParsed *d, const char *uri) {
    const char *sep = strstr(uri, "://"), *host = sep ? sep + 3 : uri;
    const char *at = memchr(host, '@', strcspn(host, "/?#"));
    if (!at) return 1;
    const char *colon = memchr(host, ':', (size_t)(at-host));
    char key[LOFT_KEY] = {0};
    int ok = 0;
    const char *end = at;
    if (colon && loft_streq(d->p.kind, "sstp")) {
        char user[LOFT_NAME];
        if (!decode(host, colon-host, user, sizeof user, 0) ||
            (*d->p.user && strcmp(user, d->p.user))) goto done;
        strcpy(d->p.user, user);
        host = colon+1;
    } else if (colon && loft_streq(d->p.kind, "trojan")) {
        if (colon == host) host++;
        else end = colon;
    } else if (colon && loft_starts(uri, "loft://")) host = colon+1;
    if (!decode(host, end-host, key, sizeof key, 0) || !*key ||
        (*d->key && strcmp(d->key, key))) goto done;
    strcpy(d->key, key);
    if (loft_starts(uri, "loft://") && uri != d->p.url) { ok = 1; goto done; }
    size_t prefix = sep ? (size_t)(sep+3-uri) : 0;
    size_t len = strlen(at+1);
    if (prefix + len >= sizeof d->p.url) goto done;
    memmove(d->p.url + prefix, at+1, len+1);
    if (uri != d->p.url) memcpy(d->p.url, uri, prefix);
    memset(d->p.url + prefix + len + 1, 0, sizeof d->p.url - prefix - len - 1);
    ok = 1;
done:
    loft_wipe(key, sizeof key);
    return ok;
}

int loft_normalize(LoftParsed *d) {
    LoftProfile *p = &d->p;
    loft_lower(p->kind);
    if (!loft_known_kind(p->kind) || !extract(d, p->url) || !endpoint(p->url)) return 0;
    if (strstr(p->url, "://") && !loft_starts(p->url, "https://") && !loft_starts(p->url, "http://") &&
        !loft_starts(p->url, "ws://") && !loft_starts(p->url, "wss://")) {
        char scheme[24];
        snprintf(scheme, sizeof scheme, "%s://", p->kind);
        if (!loft_starts(p->url, scheme)) return 0;
    }
    if (p->edge[0] && ((!loft_starts(p->edge, "http://") && !loft_starts(p->edge, "https://")) || !endpoint(p->edge))) return 0;
    if (*p->socks && !loft_streq(p->socks, "auto") && !loft_streq(p->socks, "off")) {
        const char *s = p->socks;
        if (loft_starts(s, "127.0.0.1:")) s += 10;
        else if (loft_starts(s, "[::1]:")) s += 6;
        else if (loft_starts(s, "localhost:")) s += 10;
        if (!port_valid(s)) return 0;
    }
    if (loft_streq(p->kind, "loft")) strcpy(p->kind, "get");
    /* Earlier desktop writers also listed the single foreign protocol as
       a mux front. Accept that format without propagating it on export. */
    if (loft_starts(p->kind, "loft-") || !strcmp(p->kind, "sstp") || !strcmp(p->kind, "trojan") || !strcmp(p->kind, "vless")) {
        if (*p->fronts && strcmp(p->fronts, p->kind)) return 0;
        p->fronts[0] = 0;
    } else if (strstr(p->fronts, "sstp") || strstr(p->fronts, "trojan") || strstr(p->fronts, "vless")) return 0;
    if (loft_streq(p->kind, "get") && !*p->path) strcpy(p->path, "/static/v3/build");
    char *specific = loft_streq(p->kind, "ws") ? p->ws_path :
                     loft_streq(p->kind, "h2") ? p->h2_path :
                     loft_streq(p->kind, "h3") ? p->h3_path : NULL;
    if (specific) {
        if (*specific) strcpy(p->path, specific);
        else strcpy(specific, p->path);
    }
    p->quic = loft_streq(p->kind, "quic") || strstr(p->fronts, "quic") != NULL;
    p->has_key = !!d->key[0];
    return 1;
}

static int parse_link(char *line, LoftParsed *d) {
    loft_profile_clear(&d->p);
    d->p.path[0] = d->key[0] = 0;
    char *sep = strstr(line, "://");
    if (!sep) return 0;
    char *frag = strchr(sep+3, '#');
    if (frag) {
        *frag++ = 0;
        if (!decode(frag, strlen(frag), d->p.name, sizeof d->p.name, 1)) return 0;
    }
    const char *at = memchr(sep+3, '@', strcspn(sep+3, "/?#"));
    if (!at || !authority(at+1)) return 0;
    const char *host = at+1;
    size_t hn = strcspn(host, "/?#");
    if (!*d->p.name) {
        size_t name_len = *host == '[' ? strcspn(host, "]")+1 : strcspn(host, ":/?#");
        if (name_len >= sizeof d->p.name) return 0;
        memcpy(d->p.name, host, name_len);
        d->p.name[name_len] = 0;
    }
    loft_slug(d->p.name, d->p.id, sizeof d->p.id);
    if (!loft_starts(line, "loft://")) {
        if (!loft_starts(line, "sstp://") && !loft_starts(line, "vless://") && !loft_starts(line, "trojan://")) return 0;
        memcpy(d->p.kind, line, sep-line);
        d->p.kind[sep-line] = 0;
        return extract(d, line) && loft_normalize(d);
    }
    if (!extract(d, line)) return 0;
    LoftProfile *p = &d->p;
    char scheme[8] = "", type[16] = "";
    char *q = strchr(at+1, '?');
    if (q) *q++ = 0;
    const char *path = host+hn;
    if (*path && strcmp(path, "/") && !decode(path, strlen(path), p->path, sizeof p->path, 0)) return 0;
    struct Field { const char *key; char *out; size_t size; int set; };
#define FIELD(k, v) {k, v, sizeof(v), 0}
    struct Field fields[] = {
        FIELD("get", p->path), FIELD("ws", p->ws_path), FIELD("h2", p->h2_path), FIELD("h3", p->h3_path),
        {"quic", NULL, 0, 0}, FIELD("type", type), FIELD("scheme", scheme), FIELD("cdn", p->cdn),
        FIELD("pbk", p->mask_pub), FIELD("edge", p->edge), FIELD("sni", p->sni), FIELD("inner", p->inner)
    };
#undef FIELD
    while (q && *q) {
        char *next = strchr(q, '&');
        if (next) *next++ = 0;
        char *v = strchr(q, '=');
        if (v) *v++ = 0;
        else v = q + strlen(q);
        for (size_t i = 0; i < sizeof fields / sizeof fields[0]; i++) {
            struct Field *f = &fields[i];
            if (strcmp(q, f->key)) continue;
            if (f->set++ || (f->out && !decode(v, strlen(v), f->out, f->size, 1))) return 0;
        }
        q = next;
    }
    if (*type && !loft_known_kind(type)) return 0;
    for (int i = 0; i < 5; i++) if (fields[i].set) {
        if (!*p->fronts) strcpy(p->kind, fields[i].key);
        else strcat(p->fronts, ",");
        strcat(p->fronts, fields[i].key);
    }
    if (!*p->fronts && *type) strcpy(p->kind, type);
    if (*p->fronts && !fields[0].set) *p->path = 0;
    if (!*scheme) strcpy(scheme, !strcmp(p->kind, "ws") ? "wss" : "https");
    if (strcmp(scheme, "http") && strcmp(scheme, "https") && strcmp(scheme, "ws") && strcmp(scheme, "wss")) return 0;
    snprintf(p->url, sizeof p->url, "%s://%.*s", scheme, (int)hn, host);
    return loft_normalize(d);
}

/* Treat a list as a unit. Never import only the lines that happened to parse. */
int loft_parse_share(const char *text, const char *file, LoftParsed *out, int max) {
    if (!text || !out || max < 1) return 0;
    const char *s = text + (loft_starts(text, "\xef\xbb\xbf") ? 3 : 0);
    int n = 0;
    char line[4096];
    while (*s) {
        size_t len = strcspn(s, "\n");
        if (len >= sizeof line) goto bad;
        memcpy(line, s, len);
        line[len] = 0;
        s += len;
        if (*s) s++;
        loft_trim(line);
        if (!*line || *line == '#') continue;
        if (!n && !loft_starts(line, "loft://") && !loft_starts(line, "vless://") &&
            !loft_starts(line, "trojan://") && !loft_starts(line, "sstp://")) {
            loft_wipe(line, sizeof line);
            return loft_parse_blob(text, file, out, max);
        }
        if (n >= max || !parse_link(line, &out[n])) goto bad;
        n++;
    }
    loft_wipe(line, sizeof line);
    return n;
bad:
    loft_wipe(line, sizeof line);
    loft_wipe(out, sizeof *out * (n < max ? n+1 : max));
    return 0;
}
