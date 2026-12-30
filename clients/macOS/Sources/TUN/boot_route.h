#ifndef LOFT_BOOT_ROUTE_H
#define LOFT_BOOT_ROUTE_H

#include <stdio.h>
#include <string.h>

/* A gateway argument to route delete is not a guard on Darwin. Check
   the actual unscoped IPv4 default before lifting a previous Loft hold. */
static int loft_held_default(const char *route) {
    int loopback = 0, blackhole = 0;
    for (const char *line = route; line && *line; ) {
        char label[32], value[512];
        if (sscanf(line, " %31s %511s", label, value) == 2) {
            if (!strcmp(label, "gateway:")) loopback = !strcmp(value, "127.0.0.1");
            if (!strcmp(label, "flags:")) {
                char *next = NULL;
                for (char *flag = strtok_r(value, "<,>", &next); flag; flag = strtok_r(NULL, "<,>", &next)) {
                    if (!strcmp(flag, "BLACKHOLE")) blackhole = 1;
                    if (!strcmp(flag, "IFSCOPE")) return 0;
                }
            }
        }
        line = strchr(line, '\n');
        if (line) line++;
    }
    return loopback && blackhole;
}
#endif
