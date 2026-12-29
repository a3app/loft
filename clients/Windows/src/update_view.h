/* One update operation shared by About and the optional launch offer.
   All mutations take place on the GUI thread. */
#ifndef LOFT_UPDATE_VIEW_H
#define LOFT_UPDATE_VIEW_H
#include <stddef.h>

typedef enum {
    UV_IDLE, UV_CHECKING, UV_CURRENT, UV_AVAILABLE, UV_DOWNLOADING,
    UV_INSTALLING, UV_RELAUNCH, UV_NETWORK, UV_CHECK_FAILED,
    UV_NO_ASSET, UV_DOWNLOAD_FAILED, UV_CHECKSUM, UV_APPLY_FAILED, UV_SIGNATURE, UV_INVALID_PACKAGE, UV_SERVICE_FAILED, UV_LEGACY
} UpdatePhase;

typedef struct {
    UpdatePhase phase;
    int automatic, percent;
    char version[64];
} UpdateView;

int update_busy(const UpdateView *view);
void update_about_open(UpdateView *view);
int update_begin(UpdateView *view, int automatic, int install);
int update_result(UpdateView *view, UpdatePhase phase, const char *version, int auto_enabled);
void update_label(const UpdateView *view, char *out, size_t size);
const char *update_error_key(const UpdateView *view);

#endif
