/* Windows client, portable core (also built into the host tests): connection
   profiles and app settings. Parses profile YAML, writes canonical YAML, builds
   the loft-core command line for a profile, loads and saves prefs, and parses
   the STATUS lines loft-core prints. share.c handles share links; win/store.c
   and win/session.c use the results. */
#include "profile.h"

#include "util.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

/* loft_profile_clear resets p to the defaults a new profile starts with:
   TUN and mux on, server certificate checked, SOCKS port picked automatically,
   and the GET front with its usual path. (A front is one way of carrying the
   session over HTTPS: get, ws, h2, quic, h3 or l3; mux is the stream
   multiplexer inside the session.) */
void loft_profile_clear(LoftProfile *p) {
    if (!p) return;
    memset(p, 0, sizeof *p);
    p->tun = 1;
    /* Old Windows profiles omitted this field and used the node's DNS. */
    p->dns_system = 1;
    p->mux = 1;
    p->tls_check = 1;
    loft_strlcpy(p->socks, sizeof p->socks, "auto");
    loft_strlcpy(p->kind, sizeof p->kind, "get");
    loft_strlcpy(p->path, sizeof p->path, "/static/v3/build");
}

/* known_kind reports whether k is a connection kind the client understands:
   the loft fronts, the foreign protocols loft-core can also speak (sstp,
   vless, trojan), or "loft" as an alias of get. */
int loft_known_kind(const char *k) {
    return loft_strieq(k, "get") || loft_strieq(k, "ws") || loft_strieq(k, "h2") ||
           loft_strieq(k, "quic") || loft_strieq(k, "h3") || loft_strieq(k, "l3") ||
           loft_strieq(k, "sstp") || loft_strieq(k, "vless") || loft_strieq(k, "trojan") ||
           loft_strieq(k, "loft-vless") || loft_strieq(k, "loft-trojan") ||
           loft_strieq(k, "loft-ss") || loft_strieq(k, "loft");
}

static int add_front(LoftProfile *p, char *name) {
    loft_trim(name);
    loft_unquote(name);
    loft_lower(name);
    if (!loft_known_kind(name) || !strcmp(name, "loft")) return 0;
    if (strstr(p->fronts, name)) return 1;
    if (strlen(p->fronts) + strlen(name) + 2 > sizeof p->fronts) return 0;
    if (*p->fronts) strcat(p->fronts, ",");
    strcat(p->fronts, name);
    return 1;
}

static int scalar(char *dst, size_t cap, const char *v) {
    if (strlen(v) >= cap || strpbrk(v, "\r\n")) return 0;
    strcpy(dst, v);
    return 1;
}

static int field(LoftParsed *d, const char *k, char *v) {
    LoftProfile *p = &d->p;
#define SET(member) scalar(p->member, sizeof p->member, v)
    if (!strcmp(k,"name")) return SET(name);
    if (!strcmp(k,"kind") || !strcmp(k,"type")) {
        loft_lower(v);
        return loft_known_kind(v) && SET(kind);
    }
    if (!strcmp(k,"token") || !strcmp(k,"password") || !strcmp(k,"uuid"))
        return (!*d->key || !strcmp(v, d->key)) && scalar(d->key, sizeof d->key, v);
    if (!strcmp(k,"url")) return SET(url);
    if (!strcmp(k,"path")) return SET(path);
    if (!strcmp(k,"instance_id")) return SET(instance);
    if (!strcmp(k,"user") || !strcmp(k,"username")) return SET(user);
    if (!strcmp(k,"sni") || !strcmp(k,"hostname")) return SET(sni);
    if (!strcmp(k,"dns")) return SET(dns);
    if (!strcmp(k,"edge")) return SET(edge);
    if (!strcmp(k,"cdn")) return SET(cdn);
    if (!strcmp(k,"inner")) return SET(inner);
    if (!strcmp(k,"mask_pub") || !strcmp(k,"pbk")) return SET(mask_pub);
    if (!strcmp(k,"socks5")) {
        if (!loft_bool(v, 1)) p->socks[0] = 0;
        else if (loft_bool(v, 0)) strcpy(p->socks, "auto");
        else return SET(socks);
    }
#undef SET
    if (!strcmp(k,"dns_replace")) p->dns_replace = loft_bool(v, 0);
    if (!strcmp(k,"dns_system")) p->dns_system = loft_bool(v, 0);
    if (!strcmp(k,"tls_check")) p->tls_check = loft_bool(v, 1);
    if (!strcmp(k,"pap_chap") || !strcmp(k,"pap")) p->pap = loft_bool(v, 0);
    if (!strcmp(k,"tun")) p->tun = loft_bool(v, 1);
    if (!strcmp(k,"mux")) p->mux = loft_bool(v, 1);
    if (!strcmp(k,"fronts")) {
        size_t len = strlen(v);
        if (len < 2 || *v != '[' || v[len-1] != ']') return 0;
        v[len-1] = 0;
        char *item = v+1;
        while (*item) {
            char *comma = strchr(item, ',');
            if (comma) *comma++ = 0;
            if (!add_front(p, item)) return 0;
            if (!comma) break;
            item = comma;
        }
    }
    return 1; /* Additional panel and CLI metadata. */
}

/* Commit a complete outbound only at an indentation boundary. Fields can
   appear in any order. Multiple server URLs cannot fit in one profile. */
static int outbound(LoftParsed *d, LoftParsed *item) {
    LoftProfile *p = &d->p, *ob = &item->p;
    if (!*ob->kind) strcpy(ob->kind, *p->kind ? p->kind : "get");
    if (!strcmp(ob->kind, "loft")) strcpy(ob->kind, "get");
    if (!*p->kind || !strcmp(p->kind, "loft")) strcpy(p->kind, ob->kind);
    if (*ob->url && *p->url && strcmp(p->url, ob->url)) return 0;
    if (*item->key && *d->key && strcmp(item->key, d->key)) return 0;
    if (*item->key) strcpy(d->key, item->key);
#define FILL(member) if (!*p->member) strcpy(p->member, ob->member)
    FILL(name);
    FILL(url);
    FILL(mask_pub);
    FILL(cdn);
    FILL(user);
    FILL(sni);
    if (!strcmp(ob->kind, p->kind)) { FILL(path); }
#undef FILL
    if (!strcmp(ob->kind, "ws")) strcpy(p->ws_path, ob->path);
    if (!strcmp(ob->kind, "h2")) strcpy(p->h2_path, ob->path);
    if (!strcmp(ob->kind, "h3")) strcpy(p->h3_path, ob->path);
    return add_front(p, ob->kind);
}

static int finish(LoftParsed *d, const char *file) {
    LoftProfile *p = &d->p;
    if (!*p->name && !scalar(p->name, sizeof p->name, file && *file ? file : "Loft")) return 0;
    if (!*p->kind) strcpy(p->kind, "get");
    if (!loft_normalize(d)) return 0;
    loft_slug(p->name, p->id, sizeof p->id);
    return 1;
}

static void begin_profile(LoftParsed *d) {
    loft_profile_clear(&d->p);
    d->p.kind[0] = d->p.path[0] = d->key[0] = 0;
}

/* The supported YAML subset has three list scopes. Track their indentation
   separately so a nested "- name" never consumes the next connection. */
int loft_parse_blob(const char *text, const char *file, LoftParsed *out, int max) {
    if (!text || !out || max < 1) return 0;
    const char *s = text + (loft_starts(text, "\xef\xbb\xbf") ? 3 : 0);
    char buf[4096];
    int n = 0, connections = 0, depth = -1, section = -1, item = -1, have = 0;
    enum { HEAD, FRONTS, OUT, LISTEN } mode = HEAD;
    LoftParsed ob = {0};
    begin_profile(out);
    while (*s) {
        size_t len = strcspn(s, "\n");
        if (len >= sizeof buf) goto bad;
        memcpy(buf, s, len);
        buf[len] = 0;
        s += len;
        if (*s) s++;
        int indent = (int)strspn(buf, " ");
        char *line = buf + indent;
        if (*line == '\t') goto bad;
        loft_trim(line);
        if (!*line || *line == '#' || !strcmp(line, "---")) continue;
        int dash = !strcmp(line, "-") || loft_starts(line, "- ");
        if (!strcmp(line, "connections:")) {
            if (have || connections || indent) goto bad;
            connections = 1;
            continue;
        }
        if (mode != HEAD && (indent < section || (indent == section && !dash))) {
            if (mode == OUT && (item < 0 || !outbound(&out[n], &ob))) goto bad;
            mode = HEAD;
            item = -1;
        }
        if (connections && dash && (depth < 0 || indent == depth)) {
            if (depth >= 0 && (!finish(&out[n], file) || ++n >= max)) goto bad;
            depth = indent;
            begin_profile(&out[n]);
            line++;
            while (*line == ' ') line++;
            indent = (int)(line - buf);
            dash = 0;
            if (!*line) continue;
        } else if (connections && (depth < 0 || indent <= depth)) goto bad;
        have = 1;
        if (mode == FRONTS) {
            if (!dash || !add_front(&out[n].p, line+1)) goto bad;
            continue;
        }
        LoftParsed *dest = &out[n];
        if (mode == OUT) {
            if (dash) {
                if (item >= 0 && (indent != item || !outbound(dest, &ob))) goto bad;
                loft_wipe(&ob, sizeof ob);
                item = indent;
                line++;
                if (!*line) continue;
            } else if (item < 0 || indent <= item) goto bad;
            dest = &ob;
        } else if (dash) goto bad;
        char *v = strchr(line, ':');
        if (!v) goto bad;
        *v++ = 0;
        loft_trim(line);
        loft_trim(v);
        if (!*line) goto bad;
        if (!*v && mode == HEAD) {
            if (!strcmp(line, "fronts")) mode = FRONTS;
            else if (!strcmp(line, "outbounds")) mode = OUT;
            else if (!strcmp(line, "listen")) mode = LISTEN;
            if (mode != HEAD) { section = indent; continue; }
        }
        if ((*v == '"' || *v == '\'') && (strlen(v) < 2 || v[strlen(v)-1] != *v)) goto bad;
        loft_unquote(v);
        if (!field(dest, line, v)) goto bad;
    }
    if (mode == OUT && (item < 0 || !outbound(&out[n], &ob))) goto bad;
    if (!have || !finish(&out[n], file)) goto bad;
    loft_wipe(buf, sizeof buf);
    loft_wipe(&ob, sizeof ob);
    return n+1;
bad:
    loft_wipe(out, sizeof *out * (n < max ? n+1 : max));
    loft_wipe(buf, sizeof buf);
    loft_wipe(&ob, sizeof ob);
    return 0;
}

/* append adds s to the string in dst; returns 0 if it would not fit. */
static int append(char *dst, size_t n, const char *s) {
    size_t u = strlen(dst), m = strlen(s);
    if (u + m + 1 > n) return 0;
    memcpy(dst + u, s, m + 1);
    return 1;
}

/* loft_profile_yaml writes p as canonical profile YAML into dst. key is
   written only when non-empty (export to a .loft file); the profile file
   saved on disk passes no key, because the key is kept apart, encrypted with
   DPAPI. The layout is a flat head plus an outbounds list, so the same
   text also reads as a loft CLI config. Returns 0 if dst is too small. */
int loft_profile_yaml(const LoftProfile *p, const char *key, char *dst, size_t n) {
    char q[LOFT_KEY * 2 + 3];
    const char *kind;
    if (!p || !dst || n == 0 || !loft_known_kind(p->kind) || (key && strlen(key) >= LOFT_KEY)) return 0;
    LoftParsed clean = {.p = *p};
    int valid = loft_normalize(&clean) && !clean.key[0];
    loft_wipe(&clean, sizeof clean);
    if (!valid) return 0;
    dst[0] = 0;
    kind = p->kind[0] ? p->kind : "get";
    loft_quote(p->name, q, sizeof q);
    if (!append(dst, n, "name: ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    if (loft_strieq(kind, "vless") || loft_strieq(kind, "trojan") || loft_strieq(kind, "sstp")) {
        if (!append(dst, n, "kind: ") || !append(dst, n, kind) || !append(dst, n, "\n")) return 0;
    }
    /* The secret's field name depends on the kind. */
    if (key && key[0]) {
        const char *field = "token";
        if (loft_strieq(kind, "vless")) field = "uuid";
        else if (loft_strieq(kind, "trojan") || loft_strieq(kind, "sstp")) field = "password";
        loft_quote(key, q, sizeof q);
        if (!append(dst, n, field) || !append(dst, n, ": ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    if (p->user[0]) {
        loft_quote(p->user, q, sizeof q);
        if (!append(dst, n, "username: ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    if (p->instance[0]) {
        loft_quote(p->instance, q, sizeof q);
        if (!append(dst, n, "instance_id: ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    if (p->edge[0]) {
        loft_quote(p->edge, q, sizeof q);
        if (!append(dst, n, "edge: ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    if (p->inner[0]) {
        loft_quote(p->inner, q, sizeof q);
        if (!append(dst, n, "inner: ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    if (p->sni[0]) {
        loft_quote(p->sni, q, sizeof q);
        if (!append(dst, n, "sni: ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    if (p->dns[0]) {
        loft_quote(p->dns, q, sizeof q);
        if (!append(dst, n, "dns: ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    if (p->dns_replace && !append(dst, n, "dns_replace: true\n")) return 0;
    if (!append(dst, n, p->dns_system ? "dns_system: true\n" : "dns_system: false\n")) return 0;
    if (!p->tls_check && !append(dst, n, "tls_check: false\n")) return 0;
    if (p->pap && !append(dst, n, "pap_chap: true\n")) return 0;
    if (p->fronts[0]) {
        if (!append(dst, n, "fronts: [") || !append(dst, n, p->fronts) || !append(dst, n, "]\n")) return 0;
    }
    /* Local listeners: the SOCKS5 port and whether TUN is used. */
    if (!append(dst, n, "listen:\n  socks5: ")) return 0;
    if (!p->socks[0]) {
        if (!append(dst, n, "false\n")) return 0;
    } else {
        loft_quote(p->socks, q, sizeof q);
        if (!append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    if (!append(dst, n, p->tun ? "  tun: auto\n" : "  tun: false\n")) return 0;
    if (!append(dst, n, p->mux ? "mux: true\n" : "mux: false\n")) return 0;
    loft_quote(p->name, q, sizeof q);
    /* The selected transport is always first. */
    if (!append(dst, n, "outbounds:\n  - name: ") || !append(dst, n, q) || !append(dst, n, "\n    type: ")) return 0;
    if (!append(dst, n, kind) || !append(dst, n, "\n    url: ")) return 0;
    loft_quote(p->url, q, sizeof q);
    if (!append(dst, n, q) || !append(dst, n, "\n")) return 0;
    if (p->path[0] && !loft_strieq(kind, "quic")) {
        loft_quote(p->path, q, sizeof q);
        if (!append(dst, n, "    path: ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    if (p->cdn[0]) {
        loft_quote(p->cdn, q, sizeof q);
        if (!append(dst, n, "    cdn: ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    if (p->mask_pub[0]) {
        loft_quote(p->mask_pub, q, sizeof q);
        if (!append(dst, n, "    mask_pub: ") || !append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    const char *names[] = {"ws", "h2", "h3"};
    const char *paths[] = {p->ws_path, p->h2_path, p->h3_path};
    for (unsigned i = 0; i < 3; i++) {
        if (!*paths[i] || !strcmp(names[i], kind)) continue;
        if (!append(dst, n, "  - type: ") || !append(dst, n, names[i]) || !append(dst, n, "\n    url: ")) return 0;
        loft_quote(p->url, q, sizeof q);
        if (!append(dst, n, q) || !append(dst, n, "\n    path: ")) return 0;
        loft_quote(paths[i], q, sizeof q);
        if (!append(dst, n, q) || !append(dst, n, "\n")) return 0;
    }
    return 1;
}

/* arg appends one argument to v; extra arguments past LOFT_ARGS are dropped. */
static void arg(LoftArgv *v, const char *s) {
    if (!v || v->n >= LOFT_ARGS) return;
    loft_strlcpy(v->store[v->n], LOFT_ARGN, s ? s : "");
    v->n++;
}

/* arg2 appends a flag and its value. */
static void arg2(LoftArgv *v, const char *a, const char *b) {
    arg(v, a);
    arg(v, b);
}

/* loft_build_argv builds the command line that starts loft-core (the Go
   session engine) for profile p: bin first, then the flags. socks is the
   local SOCKS5 address or "off"; tun_pipe is the named pipe to the loft
   service when the tunnel is used; instance_file is the per-profile file
   where loft-core keeps its overlay instance_id between runs. Flags that make no sense for the kind are
   left out (for example -fronts for sstp/vless/trojan/l3). Returns the
   argument count. */
int loft_build_argv(LoftArgv *v, const char *bin, const LoftProfile *p,
                    const char *socks, const char *tun_pipe, const char *instance_file) {
    const char *kind;
    if (!v || !p) return 0;
    memset(v, 0, sizeof *v);
    kind = p->kind[0] ? p->kind : "get";
    arg(v, bin && bin[0] ? bin : "loft-core.exe");
    arg(v, "-token-stdin");
    if (p->url[0]) arg2(v, "-url", p->url);
    arg2(v, "-type", kind);
    if (p->fronts[0] && !loft_strieq(kind, "sstp") && !loft_strieq(kind, "vless") && !loft_strieq(kind, "trojan") &&
        !loft_strieq(kind, "l3"))
        arg2(v, "-fronts", p->fronts);
    if (p->path[0] && (loft_strieq(kind, "get") || loft_strieq(kind, "auto"))) arg2(v, "-path", p->path);
    if (p->ws_path[0]) arg2(v, "-ws-path", p->ws_path);
    if (p->h2_path[0]) arg2(v, "-h2-path", p->h2_path);
    if (p->h3_path[0]) arg2(v, "-h3-path", p->h3_path);
    arg2(v, "-socks", socks && socks[0] ? socks : "off");
    if (!p->mux || loft_strieq(kind, "l3")) arg(v, "-mux=0");
    if (p->user[0] && loft_strieq(kind, "sstp")) arg2(v, "-user", p->user);
    if ((loft_strieq(kind, "sstp") || loft_strieq(kind, "vless") || loft_strieq(kind, "trojan")) && !p->tls_check)
        arg(v, "-insecure");
    if (p->sni[0]) arg2(v, "-sni", p->sni);
    if (p->pap && loft_strieq(kind, "sstp")) arg(v, "-pap");
    if (loft_strieq(kind, "sstp")) {
        if (p->dns[0]) arg2(v, "-dns", p->dns);
        if (p->dns_replace) arg(v, "-dns-replace");
    }
    if (p->edge[0]) arg2(v, "-edge", p->edge);
    if (p->inner[0]) arg2(v, "-inner", p->inner);
    if (p->cdn[0]) arg2(v, "-cdn", p->cdn);
    if (p->mask_pub[0]) arg2(v, "-pbk", p->mask_pub);
    if (instance_file && instance_file[0]) arg2(v, "-instance-file", instance_file);
    if (tun_pipe && tun_pipe[0]) arg2(v, "-tun-pipe", tun_pipe);
    return v->n;
}

/* loft_prefs_default fills p with the settings of a fresh install: English
   UI, file and link association on, failover and reconnect on, external IP
   shown, update check on, SOCKS share on port 1080, rates in bits. */
void loft_prefs_default(LoftPrefs *p) {
    if (!p) return;
    memset(p, 0, sizeof *p);
    loft_strlcpy(p->lang, sizeof p->lang, "en");
    loft_strlcpy(p->ext_ip_url, sizeof p->ext_ip_url, "https://api.ipify.org");
    loft_strlcpy(p->taskbar, sizeof p->taskbar, "window");
    p->assoc_file = 1;
    p->assoc_link = 1;
    p->failover = 1;
    p->defroute = 1;
    p->reconnect = 1;
    p->socks_share = 1;
    p->ext_ip = 1;
    p->update_check = 1;
    p->socks_port = 1080;
    p->rate_bits = 1;
}

/* Stage all fields and publish them together. A damaged file must never
   turn into a partial set of defaults on the next save. */
int loft_prefs_load(LoftPrefs *p, const char *yaml) {
    LoftPrefs next;
    loft_prefs_default(p);
    if (!yaml) return 1;
    next = *p;
    struct { const char *key; int *field; } flags[] = {
        {"multi",&next.multi}, {"split",&next.split}, {"simple",&next.simple}, {"login",&next.login},
        {"assoc_file",&next.assoc_file}, {"assoc_link",&next.assoc_link}, {"hold",&next.hold},
        {"auto",&next.auto_connect}, {"failover",&next.failover}, {"default_route",&next.defroute},
        {"reconnect",&next.reconnect}, {"socks_share",&next.socks_share}, {"ext_ip",&next.ext_ip},
        {"diag",&next.diag}, {"update_check",&next.update_check}, {"first_done",&next.first_done},
        {"rate_bits",&next.rate_bits}, {"native_ui",&next.native_ui}
    };
    unsigned seen = 0;
    while (*yaml) {
        char line[LOFT_URL + 64];
        size_t len = strcspn(yaml, "\n");
        if (len >= sizeof line) return 0;
        memcpy(line, yaml, len);
        line[len] = 0;
        yaml += len;
        if (*yaml) yaml++;
        loft_trim(line);
        if (!*line || *line == '#') continue;
        char *v = strchr(line, ':');
        if (!v) return 0;
        *v++ = 0;
        loft_trim(line);
        loft_unquote(v);
        unsigned bit;
        if (!strcmp(line, "lang")) {
            bit = 1;
            if (!scalar(next.lang, sizeof next.lang, v)) return 0;
        } else if (!strcmp(line, "active")) {
            bit = 2;
            if (!scalar(next.active, sizeof next.active, v)) return 0;
        } else if (!strcmp(line, "ext_ip_url")) {
            bit = 4;
            if (*v && ((!loft_starts(v, "https://") && !loft_starts(v, "http://")) ||
                        !scalar(next.ext_ip_url, sizeof next.ext_ip_url, v))) return 0;
        } else if (!strcmp(line, "taskbar")) {
            bit = 8;
            if (strcmp(v,"window") && strcmp(v,"always") && strcmp(v,"never")) return 0;
            strcpy(next.taskbar, v);
        } else if (!strcmp(line, "socks_port")) {
            bit = 16;
            long port = strtol(v, NULL, 10);
            if (port < 1 || port > 65535 || v[strspn(v, "0123456789")]) return 0;
            next.socks_port = (int)port;
        } else {
            bit = 0;
            for (unsigned i = 0; i < sizeof flags / sizeof flags[0]; i++) {
                if (strcmp(line, flags[i].key)) continue;
                bit = 32u << i;
                int value = loft_bool(v, -1);
                if (value < 0) return 0;
                *flags[i].field = value;
                break;
            }
        }
        if (seen & bit) return 0;
        seen |= bit;
    }
    if (!seen) return 0;
    *p = next;
    return 1;
}

/* loft_prefs_save writes every setting to dst in the format
   loft_prefs_load reads. Returns 0 if dst was too small. */
int loft_prefs_save(const LoftPrefs *p, char *dst, size_t n) {
    if (!p || !dst) return 0;
    int used = snprintf(dst, n,
                    "lang: %s\nactive: %s\next_ip_url: %s\ntaskbar: %s\n"
                    "multi: %s\nsplit: %s\nsimple: %s\nlogin: %s\n"
                    "assoc_file: %s\nassoc_link: %s\nhold: %s\nauto: %s\n"
                    "failover: %s\ndefault_route: %s\nreconnect: %s\n"
                    "socks_share: %s\next_ip: %s\ndiag: %s\nupdate_check: %s\n"
                    "first_done: %s\nsocks_port: %d\nrate_bits: %s\nnative_ui: %s\n",
                    p->lang, p->active, p->ext_ip_url, p->taskbar,
                    p->multi ? "true" : "false", p->split ? "true" : "false",
                    p->simple ? "true" : "false", p->login ? "true" : "false",
                    p->assoc_file ? "true" : "false", p->assoc_link ? "true" : "false",
                    p->hold ? "true" : "false", p->auto_connect ? "true" : "false",
                    p->failover ? "true" : "false", p->defroute ? "true" : "false",
                    p->reconnect ? "true" : "false", p->socks_share ? "true" : "false",
                    p->ext_ip ? "true" : "false", p->diag ? "true" : "false",
                    p->update_check ? "true" : "false", p->first_done ? "true" : "false",
                    p->socks_port, p->rate_bits ? "true" : "false", p->native_ui ? "true" : "false");
    return used > 0 && (size_t)used < n;
}

/* loft_parse_status parses one status line printed by loft-core, such as
   "STATUS state=on ip=10.0.0.2 tun=1 up=123 down=456 msg=free text". Fields are
   key=value separated by spaces; msg= is always last and keeps its spaces, so
   it is cut off first. Unknown keys are ignored. Returns 1 when a state was
   present. */
int loft_parse_status(const char *line, LoftStatus *st) {
    const char *s, *msg;
    char head[8192];
    if (!line || !st) return 0;
    memset(st, 0, sizeof *st);
    st->mux = -1;
    s = line;
    if (loft_starts(s, "STATUS ")) s += 7;
    /* Split off the free-text msg tail before reading the key=value head. */
    msg = strstr(s, " msg=");
    if (!msg && loft_starts(s, "msg=")) return 0;
    if (msg) {
        loft_strlcpy(st->msg, sizeof st->msg, msg + 5);
        if ((size_t)(msg - s) >= sizeof head) return 0;
        memcpy(head, s, (size_t)(msg - s));
        head[msg - s] = 0;
    } else {
        if (strlen(s) >= sizeof head) return 0;
        loft_strlcpy(head, sizeof head, s);
    }
    s = head;
    while (*s) {
        char key[32], val[4096];
        size_t k = 0, v = 0;
        while (*s == ' ') s++;
        if (!*s) break;
        while (*s && *s != '=' && *s != ' ' && k + 1 < sizeof key) key[k++] = *s++;
        key[k] = 0;
        if (*s != '=') {
            while (*s && *s != ' ') s++;
            continue;
        }
        s++;
        while (*s && *s != ' ' && v + 1 < sizeof val) val[v++] = *s++;
        if (*s && *s != ' ') return 0;
        val[v] = 0;
        if ((loft_streq(key, "dns") && v >= sizeof st->dns) ||
            (loft_streq(key, "gw") && v >= sizeof st->gw) ||
            (loft_streq(key, "tun") && v >= sizeof st->tun) ||
            (loft_streq(key, "ip") && v >= sizeof st->ip)) return 0;
        if (loft_streq(key, "state")) loft_strlcpy(st->state, sizeof st->state, val);
        else if (loft_streq(key, "ip")) loft_strlcpy(st->ip, sizeof st->ip, val);
        else if (loft_streq(key, "gw")) loft_strlcpy(st->gw, sizeof st->gw, val);
        else if (loft_streq(key, "dns")) loft_strlcpy(st->dns, sizeof st->dns, val);
        else if (loft_streq(key, "tun")) loft_strlcpy(st->tun, sizeof st->tun, val);
        else if (loft_streq(key, "front")) loft_strlcpy(st->front, sizeof st->front, val);
        else if (loft_streq(key, "fronts")) loft_strlcpy(st->fronts, sizeof st->fronts, val);
        else if (loft_streq(key, "routes")) loft_strlcpy(st->routes, sizeof st->routes, val);
        else if (loft_streq(key, "mtu")) {
            if (!v || v > 5 || strspn(val, "0123456789") != v) return 0;
            st->mtu = atoi(val);
            if (st->mtu < 576 || st->mtu > 65535) return 0;
        } else if (loft_streq(key, "mux")) st->mux = atoi(val);
        else if (loft_streq(key, "up")) {
            st->up = atoll(val);
            st->has_up = 1;
        } else if (loft_streq(key, "down")) {
            st->down = atoll(val);
            st->has_down = 1;
        }
    }
    return st->state[0] != 0;
}
