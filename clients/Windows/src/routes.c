/* Windows client, portable core (also built into the host tests): split-routing
   lists stored in routes.txt (zones, then services), the same file format the
   macOS client writes. Loads, saves, adds rows and imports Keenetic .bat lists.
   win/store.c reads and writes the file; win/session.c applies the routes. */
#include "routes.h"
#include "tunnel.h"

#include "util.h"

#include <stdio.h>
#include <string.h>

/* zone_init sets up one built-in zone. via says whether the zone's networks
   go through Loft (1) or straight out, bypassing it (0). */
static void zone_init(LoftZone *z, const char *id, const char *name, int via) {
    memset(z, 0, sizeof *z);
    loft_strlcpy(z->id, sizeof z->id, id);
    loft_strlcpy(z->name, sizeof z->name, name);
    z->builtin = 1;
    z->def_via = via;
    z->auto_pull = 1;
}

/* loft_routes_default gives the starting state: no services and two built-in
   zones, "local" (bypasses Loft) and "global" (goes through Loft). */
void loft_routes_default(LoftRoutes *r) {
    memset(r, 0, sizeof *r);
    zone_init(&r->zones[0], "local", "Local", 0);
    zone_init(&r->zones[1], "global", "Global", 1);
    r->nz = 2;
}

/* find_zone returns the zone with this id, or NULL. */
static LoftZone *find_zone(LoftRoutes *r, const char *id) {
    int i;
    for (i = 0; i < r->nz; i++)
        if (loft_streq(r->zones[i].id, id)) return &r->zones[i];
    return 0;
}

/* loft_routes_load reads routes.txt. The file is a list of blocks separated
   by blank lines. A block that starts with "zone: id" describes a zone (name,
   repo URL to pull lists from, built-in flag, default direction, auto pull);
   a block that starts with "set: id" describes one service: a named network
   (cidr), the zone it belongs to, and where it came from (src: me = added by
   the user, repo = pulled from the zone's list, ignore = kept but not routed).
   A service with several networks occupies consecutive rows. */
static int parse_routes(LoftRoutes *r, const char *text) {
    char line[1024];
    const char *s = text ? text : "";
    LoftZone *z = 0;
    LoftSet *set = 0;
    int mode = 0; /* 1 zone, 2 set */
    loft_routes_default(r);
    r->ns = 0;
    /* Keep the built-in zones, then overwrite fields the file sets. A file
       that names them replaces the defaults in place. */
    while (*s) {
        size_t ln = 0;
        char *k, *c;
        while (*s && *s != '\n' && ln + 1 < sizeof line) line[ln++] = *s++;
        if (*s && *s != '\n') return 0;
        line[ln] = 0;
        if (*s == '\n') s++;

        loft_trim(line);
        if (!line[0] || line[0] == '#') {
            if (!line[0]) {
                mode = 0;
                set = 0;
            }
            continue;
        }
        /* `zone:` under a set is that set's zone. A blank line ended the set. */
        if (loft_starts(line, "zone:") && mode != 2) {
            char id[32];
            loft_strlcpy(id, sizeof id, line + 5);
            loft_trim(id);
            loft_unquote(id);
            z = find_zone(r, id);
            if (!*id || (!z && r->nz == LOFT_ZONES)) return 0;
            if (!z) {
                z = &r->zones[r->nz++];
                memset(z, 0, sizeof *z);
                loft_strlcpy(z->id, sizeof z->id, id);
                loft_strlcpy(z->name, sizeof z->name, id);
                z->auto_pull = 1;
            }
            set = 0;
            mode = 1;
            continue;
        }
        /* Start of a service block. */
        if (loft_starts(line, "set:")) {

            if (r->ns >= LOFT_SETS) return 0;
            set = &r->sets[r->ns++];
            memset(set, 0, sizeof *set);
            loft_strlcpy(set->id, sizeof set->id, line + 4);
            loft_trim(set->id);
            loft_unquote(set->id);
            loft_strlcpy(set->src, sizeof set->src, "me");
            if (z) loft_strlcpy(set->zone, sizeof set->zone, z->id);
            mode = 2;
            continue;
        }
        /* Any other "key: value" line belongs to the current block. */
        c = strchr(line, ':');
        if (!c) continue;
        *c = 0;
        k = line;
        loft_trim(k);
        c++;
        loft_trim(c);
        loft_unquote(c);
        if (mode == 1 && z) {
            if (loft_streq(k, "name")) loft_strlcpy(z->name, sizeof z->name, c);
            else if (loft_streq(k, "repo")) loft_strlcpy(z->repo, sizeof z->repo, c);
            else if (loft_streq(k, "builtin")) z->builtin = loft_bool(c, 0);
            else if (loft_streq(k, "def")) z->def_via = loft_bool(c, 0);
            else if (loft_streq(k, "auto")) z->auto_pull = loft_bool(c, 1);
        } else if (mode == 2 && set) {
            if (loft_streq(k, "name")) loft_strlcpy(set->name, sizeof set->name, c);
            else if (loft_streq(k, "zone")) loft_strlcpy(set->zone, sizeof set->zone, c);
            else if (loft_streq(k, "src")) loft_strlcpy(set->src, sizeof set->src, c);
            else if (loft_streq(k, "cidr")) {
                TunnelRoute route;
                if (strlen(c) >= sizeof set->cidr || !tc_user_route(&route, c)) return 0;
                if (*set->cidr) {
                    if (r->ns == LOFT_SETS) return 0;
                    r->sets[r->ns] = *set;
                    set = &r->sets[r->ns++];
                }
                loft_strlcpy(set->cidr, sizeof set->cidr, c);
            }
            else if (loft_streq(k, "via")) {
                /* Legacy files put via on the set. false → local, true → global. */
                loft_strlcpy(set->zone, sizeof set->zone, loft_bool(c, 0) ? "global" : "local");
            }
        }
    }
    for (int i = 0; i < r->ns; i++) {
        LoftSet *item = &r->sets[i];
        if (!item->zone[0]) loft_strlcpy(item->zone, sizeof item->zone, "global");
        if (!item->cidr[0] || !find_zone(r, item->zone) ||
            (strcmp(item->src, "me") && strcmp(item->src, "repo") && strcmp(item->src, "ignore"))) return 0;
    }
    return 1;
}

int loft_routes_load(LoftRoutes *r, const char *text) {
    LoftRoutes staged;
    if (!r || !parse_routes(&staged, text)) return 0;
    *r = staged;
    return 1;
}

/* loft_routes_save writes all zones, then all services, in the format
   loft_routes_load reads. Returns 0 if dst is too small. */
int loft_routes_save(const LoftRoutes *r, char *dst, size_t n) {
    int i;
    size_t u = 0;
    if (!r || !dst || n == 0) return 0;
    dst[0] = 0;
    for (i = 0; i < r->nz; i++) {
        const LoftZone *z = &r->zones[i];
        int w = snprintf(dst + u, n - u,
                         "zone: %s\nname: %s\nbuiltin: %s\ndef: %s\nrepo: %s\nauto: %s\n\n",
                         z->id, z->name, z->builtin ? "true" : "false",
                         z->def_via ? "true" : "false", z->repo, z->auto_pull ? "true" : "false");
        if (w < 0 || u + (size_t)w >= n) return 0;
        u += (size_t)w;
    }
    for (i = 0; i < r->ns; i++) {
        const LoftSet *s = &r->sets[i];
        const LoftSet *prev = i ? s - 1 : NULL;
        int same = prev && !strcmp(prev->id, s->id) && !strcmp(prev->name, s->name) &&
                   !strcmp(prev->zone, s->zone) && !strcmp(prev->src, s->src);
        int w = same ? snprintf(dst + u, n - u, "cidr: %s\n", s->cidr) :
            snprintf(dst + u, n - u, "%sset: %s\nname: %s\nzone: %s\nsrc: %s\ncidr: %s\n",
                         i ? "\n" : "", s->id, s->name, s->zone, s->src[0] ? s->src : "me", s->cidr);
        if (w < 0 || u + (size_t)w >= n) return 0;
        u += (size_t)w;
    }
    if (r->ns) {
        if (u + 1 >= n) return 0;
        dst[u++] = '\n';
        dst[u] = 0;
    }
    return 1;
}

/* loft_routes_add appends one service for cidr. A missing name uses the cidr,
   a missing zone means "global", a missing src means "me". Returns 0 when the
   table is full or the network is invalid. */
int loft_routes_add(LoftRoutes *r, const char *zone, const char *name, const char *cidr, const char *src) {
    LoftSet *s;
    TunnelRoute check;
    if (!r || r->ns >= LOFT_SETS || !tc_user_route(&check, cidr)) return 0;
    s = &r->sets[r->ns++];
    memset(s, 0, sizeof *s);
    loft_slug(name && name[0] ? name : cidr, s->id, sizeof s->id);
    loft_strlcpy(s->name, sizeof s->name, name && name[0] ? name : cidr);
    loft_strlcpy(s->zone, sizeof s->zone, zone && zone[0] ? zone : "global");
    loft_strlcpy(s->src, sizeof s->src, src && src[0] ? src : "me");
    loft_strlcpy(s->cidr, sizeof s->cidr, cidr);
    return 1;
}

/* mask_bits turns a dotted netmask such as 255.255.0.0 into a prefix length
   (16), counting leading one bits. Returns -1 for text that is not a mask. */
static int mask_bits(const char *mask) {
    uint32_t v;
    int bits = 0;
    if (!tc_ipv4(mask, &v)) return -1;
    while (v & 0x80000000u) { bits++; v <<= 1; }
    return v ? -1 : bits;
}

/* loft_routes_import_bat replaces the pulled (src=repo) services of zone with
   the networks in a Keenetic-style .bat route list. Each useful line looks like
   "route ADD 1.2.3.0 MASK 255.255.255.0 ... rem Name"; the text after rem
   becomes the service name. Services the user added by hand stay. */
int loft_routes_import_bat(LoftRoutes *dest, const char *zone, const char *text) {
    char line[512];
    const char *s = text ? text : "";
    const char *z = zone && zone[0] ? zone : "global";
    int i, w = 0;
    LoftRoutes staged, *r = &staged;
    if (!dest) return 0;
    staged = *dest;
    for (i = 0; i < r->ns; i++) {
        if (loft_streq(r->sets[i].zone, z) && loft_streq(r->sets[i].src, "repo")) continue;
        r->sets[w++] = r->sets[i];
    }
    /* Publish only after every route fits and validates. */
    r->ns = w;
    while (*s) {
        size_t ln = 0;
        char *rem, *add;
        char addr[32], mask[32], name[64], cidr[80];
        int bits;
        while (*s && *s != '\n' && ln + 1 < sizeof line) line[ln++] = *s++;
        if (*s && *s != '\n') return 0;
        line[ln] = 0;
        if (*s == '\n') s++;
        loft_trim(line);
        add = line;
        if (*add == '@') add++;
        char command[16], action[16], keyword[16];
        int fields = sscanf(add, "%15s %15s %31s %15s %31s", command, action, addr, keyword, mask);
        if (fields < 2 || !loft_strieq(command, "route") || !loft_strieq(action, "add")) continue;
        if (fields != 5 || !loft_strieq(keyword, "mask")) return 0;
        bits = mask_bits(mask);
        if (bits < 0 || strchr(addr, '/')) return 0;
        snprintf(cidr, sizeof cidr, "%s/%d", addr, bits);
        name[0] = 0;
        rem = strstr(line, "rem ");
        if (!rem) rem = strstr(line, "REM ");
        if (rem) {
            loft_strlcpy(name, sizeof name, rem + 4);
            loft_trim(name);
        }
        if (!name[0]) loft_strlcpy(name, sizeof name, cidr);
        int ignore = loft_strieq(name, "ignore");
        if (ignore) {
            for (i = 0; i < r->ns; i++)
                if (!strcmp(r->sets[i].src, "ignore") && !strcmp(r->sets[i].zone, z) &&
                    !strcmp(r->sets[i].cidr, cidr)) break;
            if (i < r->ns) continue;
        }
        if (!loft_routes_add(r, z, name, cidr, ignore ? "ignore" : "repo")) return 0;
    }
    if (r->ns == w) return 0;
    *dest = staged;
    return 1;
}

