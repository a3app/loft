/* loft-service: Wintun adapter, IP Helper address and routes, packet pipe for loft-core.
   Windows 7 and later. The GUI is asInvoker; this process is LocalSystem.
   WintunDeleteDriver runs only on --uninstall-driver.

   Why it exists: loft.exe (the tray app in src/win/) runs as the normal user and is
   not allowed to change network settings. It asks this Windows service to do that
   over the control pipe \\.\pipe\loft-ctl: one versioned request per connection.
   Each connection attempt has its own packet pipe and a monitored GUI process.
   Wintun is a small virtual network adapter driver; wintun.dll sits next to this exe.
   The same exe also installs and removes the service (--install, --uninstall);
   setup uses the same service_control.c routines directly. */
#ifndef _WIN32_WINNT
#define _WIN32_WINNT 0x0601
#endif
#ifndef WINVER
#define WINVER 0x0601
#endif
#define WIN32_LEAN_AND_MEAN
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <shellapi.h>
#include <iphlpapi.h>
#include <sddl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include "service_control.h"
#include "update.h"

#include "network.h"
#include "hold.h"

/* Function types for the wintun.dll exports. The DLL is loaded at run time
   (load_wintun), so these mirror the signatures from wintun.h instead of linking
   an import library. */
typedef void *WAdapter;
typedef void *WSession;
typedef WAdapter(WINAPI *FnCreate)(const WCHAR *, const WCHAR *, const GUID *);
typedef void(WINAPI *FnCloseAd)(WAdapter);
typedef BOOL(WINAPI *FnDelDrv)(void);
typedef void(WINAPI *FnLuid)(WAdapter, NET_LUID *);
typedef WSession(WINAPI *FnStart)(WAdapter, DWORD);
typedef void(WINAPI *FnEnd)(WSession);
typedef HANDLE(WINAPI *FnEvent)(WSession);
typedef BYTE *(WINAPI *FnRecv)(WSession, DWORD *);
typedef void(WINAPI *FnRel)(WSession, const BYTE *);
typedef BYTE *(WINAPI *FnAlloc)(WSession, DWORD);
typedef void(WINAPI *FnSend)(WSession, const BYTE *);

/* W holds wintun.dll and the functions taken from it. All are NULL until
   load_wintun succeeds. */
static struct {
    HMODULE dll;
    FnCreate create;
    FnCloseAd close_ad;
    FnDelDrv del_drv;
    FnLuid luid;
    FnStart start;
    FnEnd end;
    FnEvent event;
    FnRecv recv;
    FnRel rel;
    FnAlloc alloc;
    FnSend send;
} W;

/* Only the controller and watchdog modify lease state, under tunnel_lock.
   Once started, packet workers share immutable handles until they join. */
static SRWLOCK tunnel_lock = SRWLOCK_INIT;
static struct {
    DWORD pid, id, started, checked;
    int active, closing, hold, network;
    WAdapter ad;
    WSession ses;
    HANDLE owner, rx, tx, pipe, connected, stop, read, written;
    TunnelConfig endpoints, applied;
    uint64_t luid;
} T;

/* Service bookkeeping: SCM status handle and record, the stop event,
   the control-pipe thread and the flag that keeps it looping. */
static SERVICE_STATUS_HANDLE SvcStatus;
static SERVICE_STATUS Svc;
static HANDLE SvcStop;
static HANDLE CtrlThread;
static volatile LONG SvcRun;

/* slog appends one timestamped line to %ProgramData%\loft\svc.log.
   The service has no window, so this file is the only trace of what it did.
   Writes stop once the file reaches 1 MiB, so the log cannot fill the disk. */
static void slog(const char *s) {
    WCHAR dir[MAX_PATH], path[MAX_PATH];
    char line[640];
    SYSTEMTIME st;
    HANDLE h;
    DWORD w, sz;
    if (!s) return;
    GetLocalTime(&st);
    snprintf(line, sizeof line, "%04u-%02u-%02u %02u:%02u:%02u %s\r\n",
             st.wYear, st.wMonth, st.wDay, st.wHour, st.wMinute, st.wSecond, s);
    if (!ExpandEnvironmentStringsW(L"%ProgramData%\\loft", dir, MAX_PATH)) return;
    CreateDirectoryW(dir, NULL);
    if (wcslen(dir) + 12 >= MAX_PATH) return;
    wcscpy(path, dir);
    wcscat(path, L"\\svc.log");
    h = CreateFileW(path, FILE_APPEND_DATA, FILE_SHARE_READ | FILE_SHARE_WRITE, NULL, OPEN_ALWAYS, FILE_ATTRIBUTE_NORMAL, NULL);
    if (h == INVALID_HANDLE_VALUE) return;
    sz = GetFileSize(h, NULL);
    if (sz != INVALID_FILE_SIZE && sz < 1024u * 1024u) WriteFile(h, line, (DWORD)strlen(line), &w, NULL);
    CloseHandle(h);
}

/* is_admin tells whether this process runs as a member of Administrators.
   --install and --uninstall need that; otherwise they re-run themselves with UAC. */
static int is_admin(void) {
    BOOL yes = FALSE;
    SID_IDENTIFIER_AUTHORITY nt = SECURITY_NT_AUTHORITY;
    PSID sid = NULL;
    if (AllocateAndInitializeSid(&nt, 2, SECURITY_BUILTIN_DOMAIN_RID, DOMAIN_ALIAS_RID_ADMINS, 0, 0, 0, 0, 0, 0, &sid)) {
        CheckTokenMembership(NULL, sid, &yes);
        FreeSid(sid);
    }
    return yes ? 1 : 0;
}

/* pipe_sd builds the security descriptor for both pipes: full access for
   SYSTEM, Administrators and interactive users (the signed-in desktop user who
   runs loft.exe), nobody else. Network logons do not get in, and the pipes also
   reject remote clients. The caller frees *sd with LocalFree. */
static int pipe_sd(SECURITY_ATTRIBUTES *sa, PSECURITY_DESCRIPTOR *sd) {
    memset(sa, 0, sizeof *sa);
    *sd = NULL;
    if (!ConvertStringSecurityDescriptorToSecurityDescriptorW(
            L"D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;IU)", SDDL_REVISION_1, sd, NULL))
        return 0;
    sa->nLength = sizeof *sa;
    sa->lpSecurityDescriptor = *sd;
    sa->bInheritHandle = FALSE;
    return 1;
}

/* loft_guid fills the fixed GUID of the Loft adapter (its bytes spell
   "loft-wintun-chk"). A fixed GUID makes Windows see the same adapter on every
   start instead of a new network each time. */
static void loft_guid(GUID *g) {
    static const unsigned char b[16] = {0x6c, 0x6f, 0x66, 0x74, 0x2d, 0x77, 0x69, 0x6e,
                                         0x74, 0x75, 0x6e, 0x2d, 0x63, 0x68, 0x6b, 0x01};
    memcpy(g, b, 16);
}

/* load_wintun loads wintun.dll from the directory of this exe (never from the
   search path, so another copy cannot be picked up) and binds every function
   into W. Returns 1 on success; a missing export counts as failure. */
static int load_wintun(void) {
    WCHAR path[MAX_PATH], *slash;
    FARPROC p;
    if (W.dll) return 1;
    if (!GetModuleFileNameW(NULL, path, MAX_PATH)) return 0;
    slash = wcsrchr(path, L'\\');
    if (!slash) return 0;
    if ((size_t)(slash - path) + 12 >= MAX_PATH) return 0;
    wcscpy(slash + 1, L"wintun.dll");
    W.dll = LoadLibraryW(path);
    if (!W.dll) return 0;
#define BIND(field, name, type)                          \
    p = GetProcAddress(W.dll, name);                     \
    if (!p) { FreeLibrary(W.dll); memset(&W, 0, sizeof W); return 0; } \
    W.field = (type)(void *)p
    BIND(create, "WintunCreateAdapter", FnCreate);
    BIND(close_ad, "WintunCloseAdapter", FnCloseAd);
    BIND(del_drv, "WintunDeleteDriver", FnDelDrv);
    BIND(luid, "WintunGetAdapterLUID", FnLuid);
    BIND(start, "WintunStartSession", FnStart);
    BIND(end, "WintunEndSession", FnEnd);
    BIND(event, "WintunGetReadWaitEvent", FnEvent);
    BIND(recv, "WintunReceivePacket", FnRecv);
    BIND(rel, "WintunReleaseReceivePacket", FnRel);
    BIND(alloc, "WintunAllocateSendPacket", FnAlloc);
    BIND(send, "WintunSendPacket", FnSend);
#undef BIND
    return 1;
}

/* The packet handle belongs to the lease. Both directions use independent
   overlapped events. No worker ever closes the pipe or the Wintun session. */
static int finish_io(OVERLAPPED *ov, DWORD *size) {
    HANDLE waits[] = {T.stop, ov->hEvent};
    if (WaitForMultipleObjects(2, waits, FALSE, INFINITE) == WAIT_OBJECT_0 + 1)
        return GetOverlappedResult(T.pipe, ov, size, FALSE);
    CancelIoEx(T.pipe, ov);
    GetOverlappedResult(T.pipe, ov, size, TRUE);
    return 0;
}

static int transfer(HANDLE event, BYTE *buf, DWORD n, int write) {
    while (n && WaitForSingleObject(T.stop, 0) == WAIT_TIMEOUT) {
        OVERLAPPED ov = {0};
        DWORD done = 0;
        ov.hEvent = event;
        ResetEvent(event);
        BOOL ok = write ? WriteFile(T.pipe, buf, n, &done, &ov) : ReadFile(T.pipe, buf, n, &done, &ov);
        if (!ok && (GetLastError() != ERROR_IO_PENDING || !finish_io(&ov, &done))) return 0;
        if (!done) return 0;
        buf += done;
        n -= done;
    }
    return !n;
}

static DWORD WINAPI rx_thread(LPVOID unused) {
    (void)unused;
    BYTE buf[65535 + 4];
    HANDLE start[] = {T.stop, T.connected};
    HANDLE wait[] = {T.stop, W.event(T.ses)};
    if (!wait[1] || WaitForMultipleObjects(2, start, FALSE, INFINITE) != WAIT_OBJECT_0 + 1) goto done;
    while (WaitForSingleObject(T.stop, 0) == WAIT_TIMEOUT) {
        DWORD n = 0;
        BYTE *pkt = W.recv(T.ses, &n);
        if (!pkt) {
            if (GetLastError() != ERROR_NO_MORE_ITEMS ||
                WaitForMultipleObjects(2, wait, FALSE, INFINITE) != WAIT_OBJECT_0 + 1) break;
            continue;
        }
        if (n >= 20 && n <= 65535) {
            memcpy(buf, &n, 4);
            memcpy(buf + 4, pkt, n);
        }
        W.rel(T.ses, pkt);
        if (n >= 20 && n <= 65535 && !transfer(T.written, buf, n + 4, 1)) break;
    }
done:
    SetEvent(T.stop);
    return 0;
}

static DWORD WINAPI tx_thread(LPVOID unused) {
    (void)unused;
    BYTE buf[65535];
    OVERLAPPED ov = {0};
    DWORD done = 0;
    ov.hEvent = T.read;
    if (!ConnectNamedPipe(T.pipe, &ov)) {
        DWORD e = GetLastError();
        if (e != ERROR_PIPE_CONNECTED && (e != ERROR_IO_PENDING || !finish_io(&ov, &done))) goto done;
    }
    SetEvent(T.connected);
    for (;;) {
        DWORD n;
        if (!transfer(T.read, (BYTE *)&n, sizeof n, 0) || n < 20 || n > sizeof buf ||
            !transfer(T.read, buf, n, 0)) break;
        BYTE *pkt = W.alloc(T.ses, n);
        if (!pkt) {
            if (GetLastError() == ERROR_BUFFER_OVERFLOW) continue;
            break;
        }
        memcpy(pkt, buf, n);
        W.send(T.ses, pkt);
    }
done:
    SetEvent(T.stop);
    return 0;
}

static void release(HANDLE *handle) {
    if (*handle && *handle != INVALID_HANDLE_VALUE) CloseHandle(*handle);
    *handle = NULL;
}

static int workers_alive(void) {
    return T.stop && WaitForSingleObject(T.stop, 0) == WAIT_TIMEOUT && T.rx && T.tx &&
           WaitForSingleObject(T.rx, 0) == WAIT_TIMEOUT && WaitForSingleObject(T.tx, 0) == WAIT_TIMEOUT;
}

static int stop_threads(void) {
    if (T.stop) SetEvent(T.stop);
    if (T.pipe && T.pipe != INVALID_HANDLE_VALUE) CancelIoEx(T.pipe, NULL);
    if ((T.rx && WaitForSingleObject(T.rx, 3000) != WAIT_OBJECT_0) ||
        (T.tx && WaitForSingleObject(T.tx, 3000) != WAIT_OBJECT_0)) return 0;
    release(&T.rx);
    release(&T.tx);
    release(&T.pipe);
    release(&T.stop);
    release(&T.connected);
    release(&T.read);
    release(&T.written);
    if (T.ses) W.end(T.ses);
    T.ses = NULL;
    return 1;
}

/* Disable forwarding before removing any routes. Keep the ledger and
   adapter on failed cleanup so the watchdog can retry safely. */
static int shutdown_tunnel(int keep_hold) {
    T.closing = 1;
    T.active = 0;
    T.hold = keep_hold;
    /* A filter error must never strand a running packet pump. */
    int guarded = !keep_hold || hold_set(1, NULL);
    if (!stop_threads()) return 0;
    if (T.network && !network_clear()) return 0;
    T.network = 0;
    if (T.ad) W.close_ad(T.ad);
    T.ad = NULL;
    if (!guarded || (!keep_hold && !hold_set(0, NULL))) return 0;
    release(&T.owner);
    memset(&T, 0, sizeof T);
    return 1;
}

static DWORD network_wait(DWORD ms) {
    HANDLE stop[] = {SvcStop, T.stop, T.owner};
    DWORD result = WaitForMultipleObjects(3, stop, FALSE, ms);
    if (result == WAIT_TIMEOUT) return ERROR_SUCCESS;
    return result == WAIT_FAILED ? GetLastError() : ERROR_OPERATION_ABORTED;
}

static int start_adapter(void) {
    SECURITY_ATTRIBUTES sa;
    PSECURITY_DESCRIPTOR sd = NULL;
    GUID id;
    NET_LUID luid;
    NET_IFINDEX index = 0;
    wchar_t path[96];
    if (!load_wintun()) return 0;
    loft_guid(&id);
    for (int attempt = 0; attempt < 2; attempt++) {
        T.ad = W.create(L"Loft", L"Loft", &id);
        if (!T.ad) return 0;
        W.luid(T.ad, &luid);
        T.ses = W.start(T.ad, 0x400000);
        if (T.ses) break;
        W.close_ad(T.ad);
        T.ad = NULL;
    }
    if (!T.ses) return 0;
    for (int i = 0; i < 30 && SvcRun; i++) {
        if (!ConvertInterfaceLuidToIndex(&luid, &index) && index) break;
        index = 0;
        Sleep(100);
    }
    if (!index || !network_init(luid, index, network_wait, slog)) return 0;
    T.luid = luid.Value;
    T.network = 1;
    if (!pipe_sd(&sa, &sd)) return 0;
    swprintf(path, 96, L"\\\\.\\pipe\\loft-tun-%lu-%lu", (unsigned long)T.pid, (unsigned long)T.id);
    T.pipe = CreateNamedPipeW(path, PIPE_ACCESS_DUPLEX | FILE_FLAG_OVERLAPPED | FILE_FLAG_FIRST_PIPE_INSTANCE,
                              PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS,
                              1, 1 << 20, 1 << 20, 0, &sa);
    LocalFree(sd);
    if (T.pipe == INVALID_HANDLE_VALUE) return 0;
    T.stop = CreateEventW(NULL, TRUE, FALSE, NULL);
    T.connected = CreateEventW(NULL, TRUE, FALSE, NULL);
    T.read = CreateEventW(NULL, TRUE, FALSE, NULL);
    T.written = CreateEventW(NULL, TRUE, FALSE, NULL);
    if (!T.stop || !T.connected || !T.read || !T.written) return 0;
    T.rx = CreateThread(NULL, 0, rx_thread, NULL, 0, NULL);
    T.tx = CreateThread(NULL, 0, tx_thread, NULL, 0, NULL);
    T.started = GetTickCount();
    return workers_alive();
}

static void watchdog(void) {
    if (!T.owner) return;
    if (T.closing || WaitForSingleObject(T.owner, 0) != WAIT_TIMEOUT || !workers_alive() ||
        (!T.active && GetTickCount() - T.started > 90000)) {
        if (!shutdown_tunnel(T.hold)) slog("cleanup pending");
    } else if (T.active && GetTickCount() - T.checked >= 3000) {
        T.checked = GetTickCount();
        if (!network_refresh()) {
            slog(network_report());
            slog("network refresh failed, reconnect required");
            shutdown_tunnel(T.hold);
        }
    }
}

static const char *on_cmd(DWORD pid, TunnelRequest *req) {
    if (req->magic != TC_MAGIC || req->hold > 1 || !pid) return "invalid control message";
    if (req->op == TC_STATUS) return NULL;
    if (req->op == TC_CLOSE && !T.owner) return NULL; /* already cleaned up on EOF */
    if (req->op == TC_RESET) {
        if (T.owner && !T.closing && !tc_owner(T.pid, T.id, pid, req->id)) return "tunnel busy";
        return shutdown_tunnel(0) ? NULL : "reset pending";
    }
    if (!req->id) return "missing tunnel id";
    if (req->op == TC_OPEN) {
        if (T.owner) return "tunnel busy";
        T.owner = OpenProcess(SYNCHRONIZE, FALSE, pid);
        if (!T.owner) return "owner unavailable";
        T.pid = pid;
        T.id = req->id;
        T.hold = req->hold || hold_active();
        if (T.hold && !hold_set(1, &T.endpoints)) {
            /* No adapter or network changes yet. Keep any existing filters. */
            release(&T.owner);
            memset(&T, 0, sizeof T);
            return "cannot enable hold";
        }
        if (!start_adapter()) {
            shutdown_tunnel(T.hold);
            return "cannot start Wintun";
        }
        return NULL;
    }
    if (!tc_owner(T.pid, T.id, pid, req->id) || T.closing) return "stale tunnel";
    if (req->op == TC_CLOSE) return shutdown_tunnel(req->hold) ? NULL : "cleanup pending";
    if (req->op == TC_CHECK) return T.active && workers_alive() ? NULL : "packet pipe down";
    if (req->op == TC_HOLD) {
        if (T.active ? !hold_online(req->hold, &T.applied, T.luid)
                     : !hold_set(req->hold, &T.endpoints)) return "hold failed";
        T.hold = req->hold;
        return NULL;
    }
    if (req->op == TC_ENDPOINTS) {
        if (T.active || req->config.count > TC_EXCLUDES) return "invalid endpoints";
        TunnelConfig endpoints = {0};
        for (unsigned i = 0; i < req->config.count; i++) {
            TunnelRoute r = req->config.routes[i];
            if (r.via != TC_SERVER || !tc_insert(&endpoints, r)) return "invalid server address";
        }
        if (T.hold && !hold_set(1, &endpoints)) return "hold exceptions failed";
        T.endpoints = endpoints;
        return NULL;
    }
    if (req->op != TC_APPLY || !tc_valid(&req->config)) return "invalid tunnel configuration";
    HANDLE waits[] = {T.stop, T.connected};
    if (WaitForMultipleObjects(2, waits, FALSE, 3000) != WAIT_OBJECT_0 + 1 ||
        !workers_alive()) return "packet pipe not ready";
    ULONG peer = 0;
    if (!req->core_pid || !GetNamedPipeClientProcessId(T.pipe, &peer) || peer != req->core_pid)
        return "unexpected packet pipe client";
    for (unsigned i = 0; i < T.endpoints.count; i++) {
        TunnelRoute endpoint = T.endpoints.routes[i];
        if (tc_dns_contains(req->config.dns, endpoint.ip)) return "DNS conflicts with server endpoint";
        for (unsigned j = 0; j < req->config.count; j++) {
            TunnelRoute row = req->config.routes[j];
            if (row.ip == endpoint.ip && row.prefix == 32 && row.via == TC_VIA)
                return "tunnel host conflicts with server endpoint";
        }
        if (!tc_insert(&req->config, endpoint)) return "route table full";
    }
    int result = network_apply(&req->config);
    if (result == 0) return network_report();
    if (result < 0 || !workers_alive()) {
        DWORD e = result < 0 ? GetLastError() : ERROR_BROKEN_PIPE;
        shutdown_tunnel(T.hold);
        SetLastError(e);
        return result < 0 ? network_report() : "tunnel configuration failed";
    }
    if (!hold_online(req->hold, &req->config, T.luid)) {
        DWORD e = GetLastError();
        /* replace_filters retains the original WFP session on failure. */
        if (T.active && network_apply(&T.applied) == 1) {
            SetLastError(e);
            return "WFP change failed, network rolled back";
        }
        shutdown_tunnel(T.hold);
        SetLastError(e);
        return "cannot apply WFP policy";
    }
    T.hold = req->hold;
    T.applied = req->config;
    T.active = 1;
    T.checked = GetTickCount();
    return NULL;
}

static void control(HANDLE pipe, TunnelRequest *req) {
    TunnelReply reply = {0};
    ULONG pid = 0;
    GetNamedPipeClientProcessId(pipe, &pid);
    AcquireSRWLockExclusive(&tunnel_lock);
    watchdog();
    SetLastError(0);
    const char *err = on_cmd(pid, req);
    if (err) {
        reply.error = GetLastError();
        if (!reply.error) reply.error = ERROR_INVALID_DATA;
        if (err == network_report()) {
            snprintf(reply.message, sizeof reply.message, "%s", err);
            network_report_clear();
        } else snprintf(reply.message, sizeof reply.message, "%s (%lu)", err, (unsigned long)reply.error);
        slog(reply.message);
    } else if (req->op == TC_APPLY || req->op == TC_CHECK) {
        snprintf(reply.message, sizeof reply.message, "%s", network_report());
        network_report_clear();
    }
    reply.magic = TC_MAGIC;
    reply.id = T.id;
    reply.held = hold_active();
    reply.active = T.active;
    ReleaseSRWLockExclusive(&tunnel_lock);
    DWORD written;
    WriteFile(pipe, &reply, sizeof reply, &written, NULL);
}

/* ctl_pipe creates one instance of the loft-ctl control pipe (message mode,
   local clients only). */
static HANDLE ctl_pipe(const wchar_t *name, SECURITY_ATTRIBUTES *sa, DWORD flags) {
    return CreateNamedPipeW(name, PIPE_ACCESS_DUPLEX | flags,
                            PIPE_TYPE_MESSAGE | PIPE_READMODE_MESSAGE | PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS,
                            PIPE_UNLIMITED_INSTANCES, 65536, 65536, 0, sa);
}

#ifdef LOFT_PREVIOUS_FIXTURE
static const char *legacy_status = "status tun=0 hold=0 idx=0";
#endif

/* ctrl_thread is the control-pipe server. For each client it reads one command,
   answers it and disconnects. Commands run one after another on this thread,
   so the tunnel state never sees two commands at once. */
static DWORD WINAPI ctrl_thread(LPVOID ready) {
    SECURITY_ATTRIBUTES sa;
    PSECURITY_DESCRIPTOR sd = NULL;
    HANDLE next = INVALID_HANDLE_VALUE;
    if (!pipe_sd(&sa, &sd)) return 1;
    wchar_t name[64] = LOFT_PIPE_CTL;
    next = ctl_pipe(name, &sa, FILE_FLAG_FIRST_PIPE_INSTANCE);
    if (next == INVALID_HANDLE_VALUE && GetLastError() == ERROR_ACCESS_DENIED) {
        /* The update connection can outlive its service. Keep the new
           listener separate until the next regular service start. */
        _snwprintf(name, 64, LOFT_PIPE_SCOPED, (unsigned long)GetCurrentProcessId());
        next = ctl_pipe(name, &sa, FILE_FLAG_FIRST_PIPE_INSTANCE);
    }
    if (next == INVALID_HANDLE_VALUE) {
        LocalFree(sd);
        return 1;
    }
    SetEvent((HANDLE)ready);
    while (SvcRun) {
        HANDLE p = next;
        TunnelRequest req;
        DWORD got = 0;
        next = INVALID_HANDLE_VALUE;
        if (p == INVALID_HANDLE_VALUE) p = ctl_pipe(name, &sa, 0);
        if (p == INVALID_HANDLE_VALUE) {
            Sleep(200);
            continue;
        }
        if (!ConnectNamedPipe(p, NULL) && GetLastError() != ERROR_PIPE_CONNECTED) {
            CloseHandle(p);
            continue;
        }
        if (!SvcRun) {
            CloseHandle(p);
            break;
        }
        /* The next instance exists before this command runs, so the client
           does not see a missing pipe between successive requests. */
        next = ctl_pipe(name, &sa, 0);
        if (ReadFile(p, &req, sizeof req, &got, NULL) && got > 0) {
            if (got == sizeof UPDATE_COMMAND - 1 && !memcmp(&req, UPDATE_COMMAND, got)) {
                if (!update_accept(p)) {
                    update_send(p, UPDATE_UNAVAILABLE);
                    CloseHandle(p);
                }
                continue;
            }
            if (got == sizeof req) control(p, &req);
            else {
                const char *response = "err update the Windows client";
                if (got == 4 && !memcmp(&req, "ping", 4)) response = "ok";
                if (got == 6 && !memcmp(&req, "status", 6)) {
#ifdef LOFT_PREVIOUS_FIXTURE
                    response = legacy_status;
#else
                    response = "status protocol=2";
#endif
                }
                WriteFile(p, response, (DWORD)strlen(response), &got, NULL);
            }
            FlushFileBuffers(p);
        }
        DisconnectNamedPipe(p);
        CloseHandle(p);
    }
    if (next != INVALID_HANDLE_VALUE) CloseHandle(next);
    LocalFree(sd);
    return 0;
}

/* report tells the Service Control Manager (SCM, the part of Windows that starts
   and stops services) the current state. Stop is accepted only while running. */
static void report(DWORD state) {
    Svc.dwServiceType = SERVICE_WIN32_OWN_PROCESS;
    Svc.dwCurrentState = state;
    Svc.dwControlsAccepted = (state == SERVICE_RUNNING) ? (SERVICE_ACCEPT_STOP | SERVICE_ACCEPT_SHUTDOWN) : 0;
    Svc.dwWin32ExitCode = (state == SERVICE_STOPPED && !SvcStop) ? ERROR_SERVICE_NOT_ACTIVE : NO_ERROR;
    Svc.dwCheckPoint = state == SERVICE_STOP_PENDING ? Svc.dwCheckPoint + 1 : 0;
    Svc.dwWaitHint = (state == SERVICE_START_PENDING || state == SERVICE_STOP_PENDING) ? 4000 : 0;
    SetServiceStatus(SvcStatus, &Svc);
}

/* handler receives stop and shutdown requests from the SCM. It only signals;
   the cleanup itself runs in ServiceMain. */
static DWORD WINAPI handler(DWORD ctrl, DWORD type, LPVOID data, LPVOID ctx) {
    (void)type;
    (void)data;
    (void)ctx;
    if (ctrl == SERVICE_CONTROL_STOP || ctrl == SERVICE_CONTROL_SHUTDOWN) {
        report(SERVICE_STOP_PENDING);
        SvcRun = 0;
        if (CtrlThread) CancelSynchronousIo(CtrlThread);
        SetEvent(SvcStop);
        return NO_ERROR;
    }
    if (ctrl == SERVICE_CONTROL_INTERROGATE) return NO_ERROR;
    return ERROR_CALL_NOT_IMPLEMENTED;
}

/* ServiceMain is the service body, called by the SCM on start. It starts the
   control-pipe thread, waits for a stop request, then stops that thread and
   removes the tunnel (adapter, routes, DNS) so nothing is left behind. */
static void WINAPI ServiceMain(DWORD argc, LPWSTR *argv) {
#ifdef LOFT_PREVIOUS_FIXTURE
    if (argc == 2 && !wcscmp(argv[1], L"tun")) legacy_status = "status tun=1 hold=0 idx=7";
    if (argc == 2 && !wcscmp(argv[1], L"hold")) legacy_status = "status tun=0 hold=1 idx=0";
#else
    (void)argc;
    (void)argv;
#endif
    SvcStatus = RegisterServiceCtrlHandlerExW(L"loft", handler, NULL);
    if (!SvcStatus) return;
    report(SERVICE_START_PENDING);
    {
        WSADATA wsa;
        WSAStartup(MAKEWORD(2, 2), &wsa);
    }
    SvcStop = CreateEventW(NULL, TRUE, FALSE, NULL);
    HANDLE ready = CreateEventW(NULL, TRUE, FALSE, NULL);
    SvcRun = 1;
    if (SvcStop && ready) CtrlThread = CreateThread(NULL, 0, ctrl_thread, ready, 0, NULL);
    HANDLE startup[2] = {ready, CtrlThread};
    if (!CtrlThread || WaitForMultipleObjects(2, startup, FALSE, 10000) != WAIT_OBJECT_0) {
        SvcRun = 0;
        if (CtrlThread) {
            do { CancelSynchronousIo(CtrlThread); } while (WaitForSingleObject(CtrlThread, 100) == WAIT_TIMEOUT);
            release(&CtrlThread);
        }
        if (ready) CloseHandle(ready);
        if (SvcStop) CloseHandle(SvcStop);
        SvcStop = NULL;
        report(SERVICE_STOPPED);
        return;
    }
    CloseHandle(ready);
    report(SERVICE_RUNNING);
    slog("service up");
    /* Stop requested: end the control thread first, so no command races the cleanup. */
    while (WaitForSingleObject(SvcStop, 250) == WAIT_TIMEOUT) {
        if (TryAcquireSRWLockExclusive(&tunnel_lock)) {
            watchdog();
            ReleaseSRWLockExclusive(&tunnel_lock);
        }
        if (WaitForSingleObject(CtrlThread, 0) != WAIT_TIMEOUT) break;
    }
    SvcRun = 0;
    while (CtrlThread && WaitForSingleObject(CtrlThread, 0) == WAIT_TIMEOUT) {
        CancelSynchronousIo(CtrlThread);
        if (WaitForSingleObject(CtrlThread, 200) == WAIT_TIMEOUT) report(SERVICE_STOP_PENDING);
    }
    release(&CtrlThread);
    for (int attempt = 0; !shutdown_tunnel(0); attempt++) {
        report(SERVICE_STOP_PENDING);
        if (attempt >= 4) { slog("incomplete cleanup at stop"); break; }
        Sleep(200);
    }
    if (SvcStop) CloseHandle(SvcStop);
    slog("service down");
    report(SERVICE_STOPPED);
}

/* elevate re-runs this exe with params through UAC ("runas") and waits up to
   2 minutes. Returns the child's exit code, or 1 when UAC was refused. */
static int elevate(const WCHAR *params) {
    WCHAR path[MAX_PATH];
    SHELLEXECUTEINFOW sei;
    GetModuleFileNameW(NULL, path, MAX_PATH);
    memset(&sei, 0, sizeof sei);
    sei.cbSize = sizeof sei;
    sei.fMask = SEE_MASK_NOCLOSEPROCESS;
    sei.lpVerb = L"runas";
    sei.lpFile = path;
    sei.lpParameters = params;
    sei.nShow = SW_SHOWNORMAL;
    if (!ShellExecuteExW(&sei)) return 1;
    if (sei.hProcess) {
        DWORD c = 1;
        WaitForSingleObject(sei.hProcess, 120000);
        GetExitCodeProcess(sei.hProcess, &c);
        CloseHandle(sei.hProcess);
        return (int)c;
    }
    return 1;
}

/* The old service speaks text. Verify the SCM peer before each exchange
   and refuse to migrate an active tunnel or a held route. */
static int service_ready(const wchar_t *dir, int old) {
    DWORD pid = update_service_pid(dir, 0);
    HANDLE pipe = service_connect(pid, 0, 5000);
    if (pipe == INVALID_HANDLE_VALUE) return 0;
    TunnelRequest req = {.magic = TC_MAGIC, .op = TC_STATUS};
    TunnelReply reply = {0};
    char status[128] = {0};
    int ok = old ? update_write(pipe, "status", 6) : update_write(pipe, &req, sizeof req);
    DWORD deadline = GetTickCount() + 5000, size = 0;
    while (ok && !size && (LONG)(deadline - GetTickCount()) > 0) {
        ok = PeekNamedPipe(pipe, NULL, 0, NULL, &size, NULL);
        if (!size) Sleep(20);
    }
    if (old) {
        ok = ok && size && size < sizeof status && update_read(pipe, status, size, deadline)
            && !strncmp(status, "status tun=0 hold=0 ", 20);
    } else {
        ok = ok && size == sizeof reply && update_read(pipe, &reply, sizeof reply, deadline)
            && reply.magic == TC_MAGIC && !reply.error;
    }
    CloseHandle(pipe);
    return ok;
}

/* The standalone commands use the same path checks and SCM waits as setup.
   Never take ownership of a different portable copy's service. */
static int manage_locked(InstallMode mode, int driver, int legacy) {
    wchar_t path[MAX_PATH], *tail;
    ServiceChange change = {0};
    int ok = 0;
    DWORD n = GetModuleFileNameW(NULL, path, MAX_PATH);
    if (!n || n >= MAX_PATH || !(tail = wcsrchr(path, L'\\')) || wcsicmp(tail + 1, L"loft-service.exe")) return 1;
    *tail = 0;
    if (!(tail = wcsrchr(path, L'\\')) || wcsicmp(tail + 1, L"bin")) return 1;
    *tail = 0;
    wchar_t current[MAX_PATH], root[MAX_PATH];
    int own = portable_target(path, current);
    if (own < 0 || (mode == LOFT_REMOVE && !own) || !portable_root(root)) return 1;
    int split = wcsicmp(path, current) != 0;
    int created = 0;
    if (legacy) {
        if (!legacy_service(current) || (own && (wcsicmp(current, path) || !service_protected(path)))
            || !service_open(&change, current, LOFT_UPDATE)
            || !change.handle || !service_flat_owned(current)) goto done;
    } else if (!service_open(&change, current, mode)) goto done;
    if ((legacy && !own) || (mode == LOFT_SETUP && !split && !service_protected(path))) {
        /* Authorize only the fixed SCM path. A legacy service owned by
           this very copy is repointed only after both files are ready. */
        int n = _snwprintf(change.path, MAX_PATH + 2, L"\"%ls\\" LOFT_SERVICE_PATH L"\"", root);
        if (n <= 0 || n >= MAX_PATH + 2 || !portable_create(root, path)) goto done;
        created = 1;
    }
    if (mode == LOFT_SETUP && change.running && !wcsicmp(change.path, change.previous)) {
        ok = 1;
        goto done;
    }
    if (legacy) {
        SERVICE_STATUS status;
        if (!service_flat_owned(current) || !QueryServiceStatus(change.handle, &status)
            || status.dwCurrentState != (change.running ? SERVICE_RUNNING : SERVICE_STOPPED)
            || (change.running && !service_ready(current, 1))) goto done;
    }
    ok = service_stop(&change) && service_apply(&change, mode, 1);
    if (ok && (legacy || created)) ok = service_ready(created ? root : path, 0);
    if (!ok) {
        if ((change.start_requested && !service_stop(&change)) || !service_restore(&change)) created = 0; /* keep files for repair */
    }
done:
    service_close(&change);
    if (created && !ok) portable_remove(root, path);
    if (split && ok && mode == LOFT_REMOVE) ok = portable_remove(root, path);
    if (ok && driver && load_wintun() && W.del_drv) W.del_drv();
    return ok ? 0 : 1;
}

static int manage_service(InstallMode mode, int driver, int legacy) {
    if (!is_admin()) return elevate(legacy ? L"--upgrade-legacy" : mode == LOFT_SETUP ? L"--install" :
                                   driver ? L"--uninstall-driver" : L"--uninstall");
    HANDLE lock = CreateMutexW(NULL, FALSE, L"Global\\LoftMaintenance");
    if (!lock) return 1;
    DWORD wait = WaitForSingleObject(lock, 0);
    int rc = 1;
    if (wait == WAIT_OBJECT_0 || wait == WAIT_ABANDONED) {
        rc = manage_locked(mode, driver, legacy);
        ReleaseMutex(lock);
    }
    CloseHandle(lock);
    return rc;
}

/* wWinMain: --install, --uninstall and --uninstall-driver do that job and exit.
   With no flag, the exe hands itself to the SCM as the "loft" service. If it was
   not started by the SCM (for example, double-clicked), it installs itself. */
int WINAPI wWinMain(HINSTANCE inst, HINSTANCE prev, LPWSTR cmd, int show) {
    int argc = 0, i, uninstall = 0, driver = 0, install = 0;
    LPWSTR *argv;
    SERVICE_TABLE_ENTRYW table[2];
    (void)inst;
    (void)prev;
    (void)cmd;
    (void)show;
    argv = CommandLineToArgvW(GetCommandLineW(), &argc);
    if (argv && argc == 2 && !wcscmp(argv[1], L"--upgrade-legacy")) {
        LocalFree(argv);
        return manage_service(LOFT_SETUP, 0, 1);
    }
    for (i = 1; argv && i < argc; i++) {
        if (wcscmp(argv[i], L"--install") == 0) install = 1;
        if (wcscmp(argv[i], L"--uninstall") == 0) uninstall = 1;
        if (wcscmp(argv[i], L"--uninstall-driver") == 0) {
            uninstall = 1;
            driver = 1;
        }
    }
    if (argv) LocalFree(argv);
    if (install) return manage_service(LOFT_SETUP, 0, 0);
    if (uninstall) return manage_service(LOFT_REMOVE, driver, 0);
    table[0].lpServiceName = L"loft";
    table[0].lpServiceProc = ServiceMain;
    table[1].lpServiceName = NULL;
    table[1].lpServiceProc = NULL;
    if (!StartServiceCtrlDispatcherW(table)) {
        if (GetLastError() == ERROR_FAILED_SERVICE_CONTROLLER_CONNECT) return manage_service(LOFT_SETUP, 0, 0);
        return 1;
    }
    return 0;
}
