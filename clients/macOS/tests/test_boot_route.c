#include "../Sources/TUN/boot_route.h"
#include <assert.h>

int main(void) {
    assert(!loft_held_default(""));
    assert(!loft_held_default("  gateway: 192.0.2.1\n  flags: <UP,GATEWAY,STATIC>\n"));
    assert(!loft_held_default("interface: utun4\nflags: <UP,STATIC>\n"));
    assert(!loft_held_default("gateway: 127.0.0.1\nflags: <UP,GATEWAY>\n"));
    assert(!loft_held_default("gateway: 192.0.2.1\nflags: <UP,BLACKHOLE>\n"));
    assert(!loft_held_default("gateway: 127.0.0.1\nflags: <UP,BLACKHOLE,IFSCOPE>\n"));
    assert(loft_held_default("  route to: default\n  gateway: 127.0.0.1\n  interface: lo0\n  flags: <UP,GATEWAY,BLACKHOLE,STATIC>\n"));
    return 0;
}
