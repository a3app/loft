/* The UI only enqueues snapshots. One worker preserves order across
   disconnect, cancellation and rapid switches between profiles. */
#include "common.h"
#include "service_control.h"
#ifndef LOFT_STORE
#include "update.h"
#endif

static SRWLOCK queue_lock = SRWLOCK_INIT;
static SvcJob *head, *tail;
static int draining;

/* svc_manage_interactive runs "bin\\loft-service.exe --install" from the app folder
   with the "runas" verb, so Windows shows the administrator (UAC) prompt.
   Waits up to two minutes and returns 1 when the installer exited with 0.
   Returns 0 when loft-service.exe is missing or the user declined the prompt. */
int svc_manage_interactive(int action) {
    wchar_t path[MAX_PATH];
    SHELLEXECUTEINFOW sei;
    DWORD code = 1;
    exe_file(path, MAX_PATH, LOFT_SERVICE_PATH);
    if (GetFileAttributesW(path) == INVALID_FILE_ATTRIBUTES) return 0;
    memset(&sei, 0, sizeof sei);
    sei.cbSize = sizeof sei;
    sei.fMask = SEE_MASK_NOCLOSEPROCESS;
    sei.lpVerb = L"runas";
    sei.lpFile = path;
    sei.lpParameters = action == TC_UPGRADE ? L"--upgrade-legacy" : action ? L"--uninstall" : L"--install";
    sei.nShow = SW_SHOWNORMAL;
    if (!ShellExecuteExW(&sei)) return 0;
    if (sei.hProcess) {
        WaitForSingleObject(sei.hProcess, 120000);
        GetExitCodeProcess(sei.hProcess, &code);
        CloseHandle(sei.hProcess);
    }
    return code == 0;
}

/* host_of copies the bare host name out of a profile URL: it skips the
   scheme ("loft://"), any "user@" part, the port and the path, and strips
   the brackets around an IPv6 literal. host is left empty when the URL has
   no usable host or the host does not fit in n bytes. */
static void host_of(const char *url, char *host, int n) {
    const char *s, *sl, *at, *end, *colon;
    if (!host || n <= 0) return;
    host[0] = 0;
    if (!url || !url[0]) return;
    s = strstr(url, "://");
    s = s ? s + 3 : url;
    sl = strpbrk(s, "/?#");
    at = strchr(s, '@');
    if (at && (!sl || at < sl)) s = at + 1;
    if (*s == '[') {
        const char *rb = strchr(s, ']');
        int len;
        if (!rb) return;
        len = (int)(rb - s - 1);
        if (len <= 0 || len >= n) return;
        memcpy(host, s + 1, (size_t)len);
        host[len] = 0;
        return;
    }
    end = s + strlen(s);
    if (sl && sl < end) end = sl;
    colon = strchr(s, ':');
    if (colon && colon < end) end = colon;
    if ((int)(end - s) <= 0 || (int)(end - s) >= n) return;
    memcpy(host, s, (size_t)(end - s));
    host[end - s] = 0;
}

/* Windows 7 has no cancellable GetAddrInfoEx. A slow resolver must not
   block the serialized service queue indefinitely or retain a job pointer. */
typedef struct {
    LONG refs;
    char host[512];
    int error, count;
    uint32_t ip[TC_EXCLUDES];
} Lookup;
static LONG resolving;

static void lookup_release(Lookup *q) {
    if (!InterlockedDecrement(&q->refs)) free(q);
}

static DWORD WINAPI resolve_ips(void *data) {
    Lookup *q = data;
    struct addrinfo hints = {0}, *res = NULL;
    hints.ai_family = AF_INET;
    hints.ai_socktype = SOCK_STREAM;
    q->error = getaddrinfo(q->host, NULL, &hints, &res);
    for (struct addrinfo *ai = res; ai; ai = ai->ai_next) {
        uint32_t ip = ntohl(((struct sockaddr_in *)ai->ai_addr)->sin_addr.s_addr);
        int i = 0;
        while (i < q->count && q->ip[i] != ip) i++;
        if (i < q->count) continue;
        if (i == TC_EXCLUDES) { q->error = ERROR_BUFFER_OVERFLOW; break; }
        q->ip[q->count++] = ip;
    }
    if (res) freeaddrinfo(res);
    InterlockedDecrement(&resolving);
    lookup_release(q);
    return 0;
}

/* A disconnect or profile switch already enqueued behind this lookup
   must not wait for Winsock. The thread owns its remaining reference. */
static int cancelled(uint32_t id) {
    int stop = 0;
    AcquireSRWLockShared(&queue_lock);
    for (SvcJob *j = head; j && !stop; j = j->next) {
        stop = j->request.op == TC_RESET || (j->request.op == TC_CLOSE && j->request.id == id);
    }
    ReleaseSRWLockShared(&queue_lock);
    return stop;
}

static int resolve_host(TunnelConfig *cfg, const char *host, char *csv, DWORD budget, uint32_t id) {
    if (!*host) return WSAHOST_NOT_FOUND;
    if (!budget) return ERROR_TIMEOUT;
    Lookup *q = calloc(1, sizeof *q);
    if (!q) return ERROR_OUTOFMEMORY;
    loft_strlcpy(q->host, sizeof q->host, host);
    q->refs = 2;
    HANDLE thread = NULL;
    if (InterlockedIncrement(&resolving) <= 4)
        thread = CreateThread(NULL, 0, resolve_ips, q, 0, NULL);
    if (!thread) {
        InterlockedDecrement(&resolving);
        free(q);
        return ERROR_BUSY;
    }
    DWORD start = GetTickCount(), wait;
    int err = ERROR_TIMEOUT;
    do {
        if (cancelled(id)) { err = ERROR_CANCELLED; break; }
        DWORD elapsed = GetTickCount() - start;
        if (elapsed >= budget) break;
        wait = WaitForSingleObject(thread, min(100, budget - elapsed));
        if (wait == WAIT_OBJECT_0) err = q->error;
    } while (wait == WAIT_TIMEOUT);
    CloseHandle(thread);
    if (!err && !q->count) err = WSANO_DATA;
    for (int i = 0; !err && i < q->count; i++) {
        uint32_t ip = q->ip[i];
        TunnelRoute r = {ip, 32, TC_SERVER};
        if (!tc_insert(cfg, r) || cfg->count > TC_EXCLUDES) {
            err = ERROR_BUFFER_OVERFLOW;
            break;
        }
        /* Each entry takes at most 15 digits/dots and one separator. */
        if (i) *csv++ = ',';
        csv += snprintf(csv, 16, "%u.%u.%u.%u", ip >> 24, (ip >> 16) & 255, (ip >> 8) & 255, ip & 255);
    }
    lookup_release(q);
    return err;
}

int svc_endpoints(TunnelConfig *cfg, SvcJob *job) {
    char node[512], edge[512];
    DWORD start = GetTickCount();
    host_of(job->url, node, sizeof node);
    int err = resolve_host(cfg, node, job->ips.node, 8000, job->request.id);
    const char *step = "node";
    if (!err && job->edge[0]) {
        step = "edge";
        host_of(job->edge, edge, sizeof edge);
        DWORD ms = GetTickCount() - start;
        if (!_stricmp(node, edge)) strcpy(job->ips.edge, job->ips.node);
        else err = resolve_host(cfg, edge, job->ips.edge, ms < 8000 ? 8000 - ms : 0, job->request.id);
    }
    snprintf(job->diagnostic, sizeof job->diagnostic,
             "DNS system last=%s ipv4=%u elapsed=%lums error=%d", step, (unsigned)cfg->count,
             (unsigned long)(GetTickCount() - start), err);
    if (err) job->retryable = err != ERROR_BUFFER_OVERFLOW;
    return !err;
}

/* A stopped or inaccessible service is different from a missing service.
   Only a positive SCM "does not exist" offers installation. */
static DWORD service_pid(SvcJob *job) {
    SC_HANDLE scm = OpenSCManagerW(NULL, NULL, SC_MANAGER_CONNECT);
    if (!scm) return 0;
    SC_HANDLE h = OpenServiceW(scm, L"loft", SERVICE_QUERY_STATUS);
    job->missing = !h && GetLastError() == ERROR_SERVICE_DOES_NOT_EXIST;
    DWORD pid = 0, needed, started = GetTickCount();
    SERVICE_STATUS_PROCESS status;
    int started_once = 0;
    while (h && QueryServiceStatusEx(h, SC_STATUS_PROCESS_INFO, (BYTE *)&status, sizeof status, &needed)) {
        job->stopped = status.dwCurrentState == SERVICE_STOPPED;
        if (status.dwCurrentState == SERVICE_RUNNING) { pid = status.dwProcessId; break; }
        if (job->request.op != TC_OPEN || GetTickCount() - started >= 15000) break;
        if (status.dwCurrentState == SERVICE_STOPPED && !started_once) {
            SC_HANDLE run = OpenServiceW(scm, L"loft", SERVICE_START);
            if (!run) break;
            started_once = StartServiceW(run, 0, NULL) || GetLastError() == ERROR_SERVICE_ALREADY_RUNNING;
            CloseServiceHandle(run);
            if (!started_once) break;
        } else if (status.dwCurrentState != SERVICE_START_PENDING && status.dwCurrentState != SERVICE_STOP_PENDING) break;
        Sleep(100);
    }
    if (h) CloseServiceHandle(h);
    CloseServiceHandle(scm);
    return pid;
}

static int exchange(DWORD pid, const TunnelRequest *req, TunnelReply *out) {
    DWORD got = 0;
    HANDLE h = service_connect(pid, FILE_FLAG_OVERLAPPED, 3000);
    if (h == INVALID_HANDLE_VALUE) return 0;
    OVERLAPPED ov = {0};
    int ok = 0;
    ov.hEvent = CreateEventW(NULL, TRUE, FALSE, NULL);
    if (ov.hEvent) {
        ok = TransactNamedPipe(h, (void *)req, sizeof *req, out, sizeof *out, &got, &ov);
        if (!ok && GetLastError() == ERROR_IO_PENDING) {
            if (WaitForSingleObject(ov.hEvent, req->op == TC_OPEN ? 30000 : 15000) == WAIT_OBJECT_0)
                ok = GetOverlappedResult(h, &ov, &got, FALSE);
            else {
                CancelIoEx(h, &ov);
                GetOverlappedResult(h, &ov, &got, TRUE);
            }
        }
    }
    if (ov.hEvent) CloseHandle(ov.hEvent);
    CloseHandle(h);
    out->message[sizeof out->message - 1] = 0;
    return ok && got == sizeof *out && out->magic == TC_MAGIC;
}

static void failure(TunnelReply *reply, const char *text) {
    memset(reply, 0, sizeof *reply);
    reply->error = ERROR_GEN_FAILURE;
    loft_strlcpy(reply->message, sizeof reply->message, text);
}

static int service_state(void) {
#ifndef LOFT_STORE
    wchar_t dir[MAX_PATH], service[MAX_PATH], registered[MAX_PATH];
    exe_dir(dir, MAX_PATH);
    int owned = dir[0] ? portable_target(dir, service) : -1;
    if (owned < 0) return SVC_UNAVAILABLE;
    if ((!owned || !wcsicmp(dir, service)) && legacy_service(registered)) return SVC_LEGACY;
    if (!owned) {
        /* portable_target also returns zero for another copy's service. */
        SC_HANDLE scm = OpenSCManagerW(NULL, NULL, SC_MANAGER_CONNECT);
        if (!scm) return SVC_UNAVAILABLE;
        SC_HANDLE h = OpenServiceW(scm, L"loft", SERVICE_QUERY_STATUS);
        int state = h ? SVC_OTHER : GetLastError() == ERROR_SERVICE_DOES_NOT_EXIST ? SVC_ABSENT : SVC_UNAVAILABLE;
        if (h) CloseServiceHandle(h);
        CloseServiceHandle(scm);
        return state;
    }
    if (wcsicmp(dir, service)) return SVC_PORTABLE;
    int known = install_location(registered);
    if (known < 0) return SVC_UNAVAILABLE;
    if ((!known || wcsicmp(registered, dir)) && !service_protected(dir)) return SVC_MIGRATE;
    return SVC_LOCAL;
#else
    return SVC_UNAVAILABLE;
#endif
}

static void perform(SvcJob *job) {
    TunnelRequest *req = &job->request;
    TunnelReply *out = &job->reply;
    if (req->op == TC_INSTALL || req->op == TC_UNINSTALL || req->op == TC_UPGRADE) {
        int remove = req->op == TC_UNINSTALL;
        int state = service_state();
        int upgrade = req->op == TC_UPGRADE;
        int allowed = upgrade ? state == SVC_LEGACY : remove ? service_managed(state) : (state == SVC_ABSENT || state == SVC_MIGRATE);
        if (!allowed || !svc_manage_interactive(upgrade ? TC_UPGRADE : remove))
            failure(out, remove ? "Loft service removal cancelled or failed" : "Loft service installation cancelled or failed");
        job->service_state = service_state();
        if (upgrade && job->service_state != SVC_PORTABLE && job->service_state != SVC_LOCAL)
            failure(out, "Legacy service migration cancelled or failed. Check active tunnels, traffic hold and service permissions.");
        return;
    }
    if (req->op == TC_STATUS || req->op == TC_OPEN || req->op == TC_RESET ||
        req->op == TC_RENAME || req->op == TC_FORGET) {
        job->service_state = service_state();
        if ((req->op == TC_RENAME || req->op == TC_FORGET) &&
            job->service_state != SVC_LOCAL && job->service_state != SVC_PORTABLE) return;
        if (job->service_state == SVC_LEGACY || job->service_state == SVC_OTHER) {
            failure(out, job->service_state == SVC_LEGACY ? "Update the old service in Settings before connecting" :
                    "Service belongs to another Loft installation");
            return;
        }
        if (job->service_state == SVC_MIGRATE && req->op == TC_OPEN) {
            job->missing = 1; /* Require an explicit install click before UAC. */
            failure(out, "Move the service to Program Files before connecting");
            return;
        }
    }
    if (req->op == TC_OPEN && cancelled(req->id)) {
        failure(out, "Tunnel request cancelled");
        return;
    }
    DWORD pid = service_pid(job);
    if (!pid) {
        if (job->stopped && (req->op == TC_RENAME || req->op == TC_FORGET)) return;
        job->retryable = !job->missing;
        failure(out, job->missing ? "Loft service is not installed" : "Loft service is not running or inaccessible");
        return;
    }
    if (!exchange(pid, req, out)) {
        failure(out, "Loft service unavailable or incompatible. Update the service and client together.");
    } else if (req->op == TC_OPEN && out->error == ERROR_RETRY) {
        /* The previous attempt is still releasing its Wintun lease. Use
           the normal bounded retry policy, never steal a live session. */
        job->retryable = 1;
    } else if (!out->error && req->op == TC_OPEN) {
        TunnelRequest servers = {.magic = TC_MAGIC, .op = TC_ENDPOINTS, .id = req->id, .hold = req->hold};
        if (!svc_endpoints(&servers.config, job)) {
            failure(out, "Cannot resolve IPv4 tunnel endpoints");
        } else if (!exchange(pid, &servers, out)) {
            job->retryable = 1;
            failure(out, "Service did not confirm the tunnel endpoints");
        }
    }
    /* Even a timed-out open can have succeeded on the service side. */
    if (out->error && req->op == TC_OPEN && (!out->magic || out->id == req->id)) {
        TunnelRequest close = {.magic = TC_MAGIC, .op = TC_CLOSE, .id = req->id, .hold = req->hold};
        TunnelReply result = {0};
        if (exchange(pid, &close, &result)) {
            out->magic = result.magic;
            out->held = result.held;
            out->primary = result.primary;
        }
    }
}

static DWORD WINAPI drain(LPVOID unused) {
    (void)unused;
    for (;;) {
        AcquireSRWLockExclusive(&queue_lock);
        SvcJob *job = head;
        if (job) head = job->next;
        else draining = 0;
        if (!head) tail = NULL;
        ReleaseSRWLockExclusive(&queue_lock);
        if (!job) return 0;
        perform(job);
        if (!PostMessageW(job->target, WM_LOFT_TUN, 0, (LPARAM)job)) free(job);
    }
}

int svc_submit(const TunnelRequest *req, const LoftProfile *profile) {
    SvcJob *job = calloc(1, sizeof *job);
    if (!job) return 0;
    job->target = g.msg;
    job->request = *req;
    if (profile && req->op == TC_OPEN) {
        loft_strlcpy(job->url, sizeof job->url, profile->url);
        loft_strlcpy(job->edge, sizeof job->edge, profile->edge);
    }
    AcquireSRWLockExclusive(&queue_lock);
    if (head) tail->next = job;
    else head = job;
    if (!draining && !QueueUserWorkItem(drain, NULL, WT_EXECUTELONGFUNCTION)) {
        head = NULL;
        ReleaseSRWLockExclusive(&queue_lock);
        free(job);
        return 0;
    }
    draining = 1;
    tail = job;
    ReleaseSRWLockExclusive(&queue_lock);
    return 1;
}
