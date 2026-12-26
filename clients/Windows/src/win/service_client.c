/* The UI only enqueues snapshots. One worker preserves order across
   disconnect, cancellation and rapid switches between profiles. */
#include "common.h"

static SRWLOCK queue_lock = SRWLOCK_INIT;
static SvcJob *head, *tail;
static int draining;

/* svc_install_interactive runs "bin\\loft-service.exe --install" from the app folder
   with the "runas" verb, so Windows shows the administrator (UAC) prompt.
   Waits up to two minutes and returns 1 when the installer exited with 0.
   Returns 0 when loft-service.exe is missing or the user declined the prompt. */
static int svc_install_interactive(void) {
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
    sei.lpParameters = L"--install";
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

static int endpoints(TunnelConfig *cfg, const char *url) {
    char host[512];
    host_of(url, host, sizeof host);
    if (!host[0]) return 0;
    struct addrinfo hints = {0}, *res = NULL;
    hints.ai_family = AF_INET;
    hints.ai_socktype = SOCK_STREAM;
    if (getaddrinfo(host, NULL, &hints, &res)) return 0;
    int ok = 1;
    for (struct addrinfo *ai = res; ai; ai = ai->ai_next) {
        struct sockaddr_in *a = (struct sockaddr_in *)ai->ai_addr;
        TunnelRoute r = {ntohl(a->sin_addr.s_addr), 32, TC_SERVER};
        if (!tc_insert(cfg, r) || cfg->count > TC_EXCLUDES) { ok = 0; break; }
    }
    freeaddrinfo(res);
    return ok && cfg->count;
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
    const wchar_t *path = L"\\\\.\\pipe\\loft-ctl";
    DWORD start = GetTickCount(), got = 0;
    HANDLE h;
    do {
        h = CreateFileW(path, GENERIC_READ | GENERIC_WRITE, 0, NULL, OPEN_EXISTING,
                        FILE_FLAG_OVERLAPPED | SECURITY_SQOS_PRESENT | SECURITY_IDENTIFICATION, NULL);
        if (h != INVALID_HANDLE_VALUE) break;
        DWORD err = GetLastError();
        if (err != ERROR_PIPE_BUSY && err != ERROR_FILE_NOT_FOUND) return 0;
        if (!WaitNamedPipeW(path, 100)) Sleep(20);
    } while (GetTickCount() - start < 3000);
    if (h == INVALID_HANDLE_VALUE) return 0;
    DWORD mode = PIPE_READMODE_MESSAGE;
    ULONG peer;
    OVERLAPPED ov = {0};
    int ok = 0;
    ov.hEvent = CreateEventW(NULL, TRUE, FALSE, NULL);
    if (ov.hEvent && GetNamedPipeServerProcessId(h, &peer) && peer == pid &&
        SetNamedPipeHandleState(h, &mode, NULL, NULL)) {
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

static void perform(SvcJob *job) {
    TunnelRequest *req = &job->request;
    TunnelReply *out = &job->reply;
    if (req->op == TC_INSTALL) {
        if (!svc_install_interactive()) failure(out, "Loft service installation failed");
        return;
    }
    DWORD pid = service_pid(job);
    if (!pid) {
        job->retryable = !job->missing;
        failure(out, job->missing ? "Loft service is not installed" : "Loft service is not running or inaccessible");
        return;
    }
    if (!exchange(pid, req, out)) {
        failure(out, "Loft service unavailable or incompatible. Update the service and client together.");
    } else if (!out->error && req->op == TC_OPEN) {
        TunnelRequest servers = {TC_MAGIC, TC_ENDPOINTS, req->id, req->hold, 0, {0}};
        if (!endpoints(&servers.config, job->url) ||
            (job->edge[0] && !endpoints(&servers.config, job->edge))) {
            job->retryable = 1;
            failure(out, "Cannot resolve IPv4 tunnel endpoints");
        } else if (!exchange(pid, &servers, out))
            failure(out, "Service did not confirm the tunnel endpoints");
    }
    /* Even a timed-out open can have succeeded on the service side. */
    if (out->error && req->op == TC_OPEN && (!out->magic || out->id == req->id)) {
        TunnelRequest close = {TC_MAGIC, TC_CLOSE, req->id, req->hold, 0, {0}};
        TunnelReply result = {0};
        if (exchange(pid, &close, &result)) {
            out->magic = result.magic;
            out->held = result.held;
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
    if (profile) {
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
