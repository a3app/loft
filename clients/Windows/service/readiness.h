#ifndef LOFT_READINESS_H
#define LOFT_READINESS_H
#include <stdint.h>

/* A single deadline per stage, including all resolvers. The service holds
   the tunnel lock, so waits must be interruptible without taking that lock. */
typedef struct {
    uint32_t elapsed, attempts;
    int expired;
} Readiness;

enum { PROBE_FAILED = -1, PROBE_PENDING, PROBE_READY };

static int await_ready(Readiness *r, uint32_t limit, uint32_t (*clock_ms)(void),
                       int (*wait_ms)(uint32_t), int (*probe)(const void *), const void *arg) {
    uint32_t start = clock_ms(), delay = 0;
    *r = (Readiness){0};
    for (;;) {
        if (!wait_ms(delay)) {
            r->elapsed = clock_ms() - start;
            return 0;
        }
        r->attempts++;
        int result = probe(arg);
        r->elapsed = clock_ms() - start;
        if (result != PROBE_PENDING) return result == PROBE_READY;
        if (r->elapsed >= limit) {
            r->expired = 1;
            return 0;
        }
        delay = limit - r->elapsed;
        if (delay > 50) delay = 50;
    }
}
#endif
