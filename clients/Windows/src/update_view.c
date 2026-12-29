#include "update_view.h"
#include "l10n.h"
#include "util.h"
#include <stdio.h>
#include <string.h>

int update_busy(const UpdateView *v) {
    return v->phase == UV_CHECKING || v->phase == UV_DOWNLOADING ||
           v->phase == UV_INSTALLING || v->phase == UV_RELAUNCH;
}

/* Reopening About starts with a fresh check button, unless a job is
   already running. A pending launch check can finish inline there. */
void update_about_open(UpdateView *v) {
    if (!update_busy(v)) *v = (UpdateView){0};
    v->automatic = 0;
}

int update_begin(UpdateView *v, int automatic, int install) {
    if (update_busy(v)) return 0;
    if (install) {
        if (automatic || !v->version[0]) return 0;
        v->phase = UV_DOWNLOADING;
        v->percent = 0;
        v->automatic = 0;
    } else {
        *v = (UpdateView){.phase = UV_CHECKING, .automatic = automatic};
    }
    return 1;
}

/* Only a successful, still-enabled launch check may open a second window.
   A failed download keeps its exact offer so the next click can retry. */
int update_result(UpdateView *v, UpdatePhase phase, const char *version, int auto_enabled) {
    int automatic = v->automatic;
    if (v->phase == UV_CHECKING) {
        if (phase == UV_AVAILABLE) {
            if (version && *version == 'v') version++;
            if (!version || !*version || strlen(version) >= sizeof v->version) phase = UV_CHECK_FAILED;
            else loft_strlcpy(v->version, sizeof v->version, version);
        }
    } else if (v->phase != UV_DOWNLOADING && v->phase != UV_INSTALLING) return 0;
    v->phase = phase;
    v->automatic = 0;
    if (!automatic) return 0;
    if (phase == UV_AVAILABLE && auto_enabled) return 1;
    *v = (UpdateView){0};
    return 0;
}

const char *update_error_key(const UpdateView *v) {
    switch (v->phase) {
    case UV_NETWORK: return "upd_err_net";
    case UV_CHECK_FAILED: return "upd_err";
    case UV_NO_ASSET: return "upd_err_asset";
    case UV_DOWNLOAD_FAILED: return "update.download_failed";
    case UV_CHECKSUM: return "upd_err_sum";
    case UV_APPLY_FAILED: return "upd_err_copy";
    case UV_LEGACY: return "svc.legacy";
    case UV_SERVICE_FAILED: return "update.service_failed";
    case UV_INVALID_PACKAGE: return "update.invalid";
    case UV_SIGNATURE: return "update.signature";
    default: return NULL;
    }
}

void update_label(const UpdateView *v, char *out, size_t size) {
    const char *key;
    switch (v->phase) {
    case UV_CHECKING: key = "upd_checking"; break;
    case UV_CURRENT: key = "upd_current"; break;
    case UV_DOWNLOADING: {
        char pct[12] = "";
        if (v->percent >= 0) snprintf(pct, sizeof pct, "%d", v->percent);
        loft_tf(out, size, "upd_downloading", pct);
        return;
    }
    case UV_INSTALLING: key = "upd_installing"; break;
    case UV_RELAUNCH: key = "upd_relaunch"; break;
    default:
        if (v->version[0]) {
            loft_tf(out, size, "upd_install", v->version);
            return;
        }
        key = "upd_check";
    }
    loft_strlcpy(out, size, loft_t(key));
}
