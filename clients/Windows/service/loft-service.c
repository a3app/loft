/* loft-service: per-profile Wintun adapters, IP Helper routes and loft-core packet pipes.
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

#include "adapter.h"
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
   The packet pipe stays open if the driver invalidates its rings. */
static SRWLOCK tunnel_lock = SRWLOCK_INIT;
enum { RING_CAPACITY = 0x400000 };
/* An idle adapter is not a live lease. It has no packet pipe, address,
   DNS or routes. It belongs to an account/profile pair until deletion. */
typedef struct {
    AdapterIdentity identity;
    WAdapter handle;
    NET_LUID luid;
    int busy, forget;
    ULONGLONG last_use;
} Adapter;

typedef struct {
    unsigned slot;
    DWORD pid, id, started, checked, cleanup_tick, cleanup_attempts, last_attempt;
    volatile LONG worker_failed, rebound;
    SRWLOCK rings;
    GUID interface_guid;
    NET_IFINDEX interface_index;
    int active, closing, network, legacy, prepared, primary;
    uint32_t priority;
    Adapter *adapter;
    WSession ses;
    HANDLE owner, rx, tx, pipe, connected, stop, read, written;
    TunnelConfig endpoints, node, applied;
    uint64_t luid;
} Tunnel;
static Tunnel tunnels[TC_SLOTS];
static Adapter adapters[LOFT_PROFILES];
static TunnelPolicy policy;
static uint32_t preferred;
static GUID preferred_adapter;
static int holding, have_policy;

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

/* Keep the old single-adapter identity for v2 desktops only. */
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
   overlapped events. No worker ever closes the pipe. */
static int finish_io(Tunnel *t, OVERLAPPED *ov, DWORD *size) {
    HANDLE waits[] = {t->stop, ov->hEvent};
    if (WaitForMultipleObjects(2, waits, FALSE, INFINITE) == WAIT_OBJECT_0 + 1)
        return GetOverlappedResult(t->pipe, ov, size, FALSE);
    CancelIoEx(t->pipe, ov);
    GetOverlappedResult(t->pipe, ov, size, TRUE);
    return 0;
}

static int transfer(Tunnel *t, HANDLE event, BYTE *buf, DWORD n, int write) {
    while (n && WaitForSingleObject(t->stop, 0) == WAIT_TIMEOUT) {
        OVERLAPPED ov = {0};
        DWORD done = 0;
        ov.hEvent = event;
        ResetEvent(event);
        BOOL ok = write ? WriteFile(t->pipe, buf, n, &done, &ov) : ReadFile(t->pipe, buf, n, &done, &ov);
        if (!ok && (GetLastError() != ERROR_IO_PENDING || !finish_io(t, &ov, &done))) return 0;
        if (!done) return 0;
        buf += done;
        n -= done;
    }
    return !n;
}

/* Report the first failing direction, not the other worker's cancellation.
   The controller joins both threads before reusing this slot. */
static void worker_stopped(Tunnel *t, const char *stage, DWORD error) {
    if (WaitForSingleObject(t->stop, 0) != WAIT_TIMEOUT ||
        InterlockedCompareExchange(&t->worker_failed, 1, 0)) return;
    SetEvent(t->stop);
    char detail[150];
    snprintf(detail, sizeof detail, "packet stop id=%lu slot=%u stage=%s win32=%lu",
             t->id, t->slot, stage, error);
    slog(detail);
}

/* Windows 7 can invalidate the rings of a live adapter during installation
   of a second one. Only RX waits on the session event and can replace it.
   Exclude TX from Allocate through Send. Never hold this lock for pipe I/O
   or acquire tunnel_lock here (shutdown joins the workers under it). */
static int reopen_rings(Tunnel *t, HANDLE *event) {
    DWORD start = GetTickCount(), error = ERROR_NOT_READY;
    unsigned attempts = 0;
    HANDLE cancel[] = {t->stop, SvcStop, t->owner};
    AcquireSRWLockExclusive(&t->rings);
    InterlockedExchange(&t->rebound, 1);
    W.end(t->ses);
    t->ses = NULL;
    for (DWORD delay = 0; GetTickCount() - start < 3000; delay = 100) {
        if (WaitForMultipleObjects(ARRAYSIZE(cancel), cancel, FALSE, delay) != WAIT_TIMEOUT) {
            error = ERROR_OPERATION_ABORTED;
            break;
        }
        attempts++;
        MIB_IF_ROW2 row = {0};
        row.InterfaceLuid = t->adapter->luid;
        error = GetIfEntry2(&row);
        if (error) continue;
        if (row.InterfaceIndex != t->interface_index || !IsEqualGUID(&row.InterfaceGuid, &t->interface_guid)) {
            error = ERROR_DEVICE_REMOVED;
            break;
        }
        t->ses = W.start(t->adapter->handle, RING_CAPACITY);
        if (t->ses) {
            *event = W.event(t->ses);
            if (*event) break;
            W.end(t->ses);
            t->ses = NULL;
            error = ERROR_INVALID_HANDLE;
            break;
        }
        error = GetLastError();
    }
    int ok = t->ses != NULL;
    ReleaseSRWLockExclusive(&t->rings);
    char detail[160];
    snprintf(detail, sizeof detail, "wintun rebind id=%lu slot=%u tun=%lu trigger=%lu win32=%lu attempts=%u elapsed=%lums",
             t->id, t->slot, t->interface_index, (DWORD)ERROR_HANDLE_EOF, ok ? 0UL : error, attempts, GetTickCount() - start);
    slog(detail);
    SetLastError(error);
    return ok;
}

static DWORD WINAPI rx_thread(LPVOID data) {
    Tunnel *t = data;
    BYTE buf[65535 + 4];
    HANDLE start[] = {t->stop, t->connected};
    HANDLE wait[] = {t->stop, W.event(t->ses)};
    DWORD last_rebind = GetTickCount() - 5000;
    const char *stage = "pipe-wait";
    if (!wait[1] || WaitForMultipleObjects(2, start, FALSE, INFINITE) != WAIT_OBJECT_0 + 1) goto done;
    while (WaitForSingleObject(t->stop, 0) == WAIT_TIMEOUT) {
        DWORD n = 0;
        stage = "wintun-receive";
        BYTE *pkt = W.recv(t->ses, &n);
        if (!pkt) {
            DWORD error = GetLastError();
            if (error == ERROR_HANDLE_EOF && GetTickCount() - last_rebind >= 5000) {
                stage = "wintun-rebind";
                if (!reopen_rings(t, &wait[1])) break;
                last_rebind = GetTickCount();
                continue;
            }
            if (error != ERROR_NO_MORE_ITEMS) { SetLastError(error); break; }
            stage = "wintun-wait";
            if (WaitForMultipleObjects(2, wait, FALSE, INFINITE) != WAIT_OBJECT_0 + 1) break;
            continue;
        }
        if (n >= 20 && n <= 65535) {
            memcpy(buf, &n, 4);
            memcpy(buf + 4, pkt, n);
        }
        W.rel(t->ses, pkt);
        stage = "pipe-write";
        if (n >= 20 && n <= 65535 && !transfer(t, t->written, buf, n + 4, 1)) break;
    }
done:
    worker_stopped(t, stage, GetLastError());
    return 0;
}

static DWORD WINAPI tx_thread(LPVOID data) {
    Tunnel *t = data;
    BYTE buf[65535];
    OVERLAPPED ov = {0};
    DWORD done = 0;
    const char *stage = "pipe-connect";
    ov.hEvent = t->read;
    if (!ConnectNamedPipe(t->pipe, &ov)) {
        DWORD e = GetLastError();
        if (e != ERROR_PIPE_CONNECTED && (e != ERROR_IO_PENDING || !finish_io(t, &ov, &done))) goto done;
    }
    SetEvent(t->connected);
    for (;;) {
        DWORD n;
        stage = "pipe-read";
        if (!transfer(t, t->read, (BYTE *)&n, sizeof n, 0)) break;
        if (n < 20 || n > sizeof buf) { SetLastError(ERROR_INVALID_DATA); break; }
        if (!transfer(t, t->read, buf, n, 0)) break;
        stage = "wintun-allocate";
        AcquireSRWLockShared(&t->rings);
        BYTE *pkt = t->ses ? W.alloc(t->ses, n) : NULL;
        DWORD error = pkt ? 0 : t->ses ? GetLastError() : ERROR_INVALID_HANDLE;
        if (pkt) {
            memcpy(pkt, buf, n);
            W.send(t->ses, pkt);
        }
        ReleaseSRWLockShared(&t->rings);
        /* A disconnected ring also signals the RX event. Do not kill
           the pipe if TX observes the disconnect first. */
        if (!pkt && error != ERROR_BUFFER_OVERFLOW && error != ERROR_HANDLE_EOF) {
            SetLastError(error);
            break;
        }
    }
done:
    worker_stopped(t, stage, GetLastError());
    return 0;
}

static void release(HANDLE *handle) {
    if (*handle && *handle != INVALID_HANDLE_VALUE) CloseHandle(*handle);
    *handle = NULL;
}

static int workers_alive(const Tunnel *t) {
    return t->stop && WaitForSingleObject(t->stop, 0) == WAIT_TIMEOUT && t->rx && t->tx &&
           WaitForSingleObject(t->rx, 0) == WAIT_TIMEOUT && WaitForSingleObject(t->tx, 0) == WAIT_TIMEOUT;
}

static int stop_threads(Tunnel *t) {
    if (t->stop) SetEvent(t->stop);
    if (t->pipe && t->pipe != INVALID_HANDLE_VALUE) CancelIoEx(t->pipe, NULL);
    if ((t->rx && WaitForSingleObject(t->rx, 3000) != WAIT_OBJECT_0) ||
        (t->tx && WaitForSingleObject(t->tx, 3000) != WAIT_OBJECT_0)) return 0;
    release(&t->rx);
    release(&t->tx);
    release(&t->pipe);
    release(&t->stop);
    release(&t->connected);
    release(&t->read);
    release(&t->written);
    return 1;
}

static void drop_adapter(Adapter *a) {
    if (a->handle) W.close_ad(a->handle);
    memset(a, 0, sizeof *a);
}

static Adapter *adapter_lookup(const AdapterIdentity *id, int allocate) {
    Adapter *free_slot = NULL;
    for (unsigned i = 0; i < LOFT_PROFILES; i++) {
        Adapter *a = &adapters[i];
        if (a->handle && IsEqualGUID(&id->guid, &a->identity.guid)) return a;
        if (!a->busy && (!free_slot || a->last_use < free_slot->last_use)) free_slot = a;
    }
    if (!allocate || !free_slot) return NULL;
    if (free_slot->handle) drop_adapter(free_slot);
    free_slot->identity = *id;
    return free_slot;
}

static int rename_adapter(Adapter *a, const AdapterIdentity *id) {
    if (!wcscmp(a->identity.alias, id->alias)) return 1;
    if (!adapter_rename(a->luid, id->alias)) return 0;
    a->identity = *id;
    return 1;
}

static int adapter_failure(const char *step, DWORD error) {
    char detail[128];
    if (!error) error = ERROR_GEN_FAILURE;
    snprintf(detail, sizeof detail, "adapter failed stage=%s win32=%lu", step, error);
    slog(detail);
    SetLastError(error);
    return 0;
}

/* WintunCloseAdapter can return before IP Helper releases the alias.
   Wait for a present interface to leave, but do not confuse a cached
   alias for an already removed LUID with a live adapter. Never rename
   another network connection to make room. */
static int alias_available(const WCHAR *alias, HANDLE owner) {
    HANDLE waits[] = {SvcStop, owner};
    DWORD start = GetTickCount();
    for (;;) {
        NET_LUID other;
        if (ConvertInterfaceAliasToLuid(alias, &other) != NO_ERROR) return 1;
        PMIB_IF_TABLE2 table = NULL;
        DWORD e = GetIfTable2(&table);
        if (e) return adapter_failure("alias-query", e);
        int present = 0;
        for (ULONG i = 0; i < table->NumEntries; i++) {
            const MIB_IF_ROW2 *row = &table->Table[i];
            if (!wcsicmp(row->Alias, alias) && row->OperStatus != IfOperStatusNotPresent) {
                present = 1;
                break;
            }
        }
        FreeMibTable(table);
        if (!present) {
            slog("adapter alias cached after interface removal");
            return 1;
        }
        if (GetTickCount() - start >= 3000) return adapter_failure("alias-busy", ERROR_DUP_NAME);
        if (WaitForMultipleObjects(ARRAYSIZE(waits), waits, FALSE, 100) != WAIT_TIMEOUT)
            return adapter_failure("alias-cancel", ERROR_OPERATION_ABORTED);
    }
}

static int acquire_adapter(Tunnel *t, const TunnelProfile *profile) {
    AdapterIdentity id = {0};
    if (t->legacy) {
        loft_guid(&id.guid);
        wcscpy(id.alias, L"Loft");
    } else if (!adapter_identity(t->owner, profile, &id)) return adapter_failure("identity", GetLastError());
    Adapter *a = adapter_lookup(&id, 1);
    if (!a || a->busy) {
        for (unsigned i = 0; a && i < TC_SLOTS; i++)
            if (tunnels[i].adapter == a && tunnels[i].closing)
                return adapter_failure("profile-cleanup", ERROR_RETRY);
        return adapter_failure("profile-busy", ERROR_BUSY);
    }
    t->adapter = a;
    a->busy = 1;
    a->forget = t->legacy;
    if (a->handle && !rename_adapter(a, &id)) slog("adapter rename deferred");
    for (int attempt = 0; attempt < 2; attempt++) {
        int reused = a->handle != NULL;
        if (!a->handle) {
            if (!alias_available(id.alias, t->owner)) return 0;
            a->identity = id;
            a->handle = W.create(id.alias, L"Loft", &id.guid);
            if (!a->handle) return adapter_failure("create", GetLastError());
            W.luid(a->handle, &a->luid);
        }
        t->ses = W.start(a->handle, RING_CAPACITY);
        if (t->ses) {
            WCHAR guid[39];
            char detail[180];
            if (!ConvertInterfaceLuidToGuid(&a->luid, &t->interface_guid) &&
                StringFromGUID2(&t->interface_guid, guid, ARRAYSIZE(guid))) {
                snprintf(detail, sizeof detail, "adapter %s id=%lu priority=%u guid=%.38ls",
                         reused ? "reused" : "created", t->id, t->priority, guid);
                slog(detail);
            }
            return 1;
        }
        DWORD error = GetLastError();
        W.close_ad(a->handle);
        a->handle = NULL;
        if (attempt) return adapter_failure("session", error);
    }
    return 0;
}

static int start_adapter(Tunnel *t, const TunnelProfile *profile) {
    SECURITY_ATTRIBUTES sa;
    PSECURITY_DESCRIPTOR sd = NULL;
    NET_IFINDEX index = 0;
    wchar_t path[96];
    if (!load_wintun()) return adapter_failure("load", GetLastError());
    if (!acquire_adapter(t, profile)) return 0;
    NET_LUID luid = t->adapter->luid;
    for (int i = 0; i < 30 && SvcRun; i++) {
        if (!ConvertInterfaceLuidToIndex(&luid, &index) && index) break;
        index = 0;
        Sleep(100);
    }
    t->stop = CreateEventW(NULL, TRUE, FALSE, NULL);
    if (!index || !t->stop || !network_init(t->slot, luid, index, SvcStop, t->stop, t->owner, slog)) {
        t->adapter->forget = 1;
        return adapter_failure(index ? "network" : "interface-index", index ? GetLastError() : ERROR_TIMEOUT);
    }
    t->luid = luid.Value;
    t->interface_index = index;
    InitializeSRWLock(&t->rings);
    t->network = 1;
    if (!pipe_sd(&sa, &sd)) return adapter_failure("pipe-security", GetLastError());
    swprintf(path, 96, L"\\\\.\\pipe\\loft-tun-%lu-%lu", (unsigned long)t->pid, (unsigned long)t->id);
    t->pipe = CreateNamedPipeW(path, PIPE_ACCESS_DUPLEX | FILE_FLAG_OVERLAPPED | FILE_FLAG_FIRST_PIPE_INSTANCE,
                              PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS,
                              1, 1 << 20, 1 << 20, 0, &sa);
    DWORD pipe_error = GetLastError();
    LocalFree(sd);
    if (t->pipe == INVALID_HANDLE_VALUE) return adapter_failure("pipe", pipe_error);
    t->connected = CreateEventW(NULL, TRUE, FALSE, NULL);
    t->read = CreateEventW(NULL, TRUE, FALSE, NULL);
    t->written = CreateEventW(NULL, TRUE, FALSE, NULL);
    if (!t->stop || !t->connected || !t->read || !t->written) return adapter_failure("events", GetLastError());
    t->rx = CreateThread(NULL, 0, rx_thread, t, 0, NULL);
    t->tx = CreateThread(NULL, 0, tx_thread, t, 0, NULL);
    t->started = GetTickCount();
    return workers_alive(t) || adapter_failure("workers", GetLastError());
}

static Tunnel *lookup(DWORD pid, DWORD id) {
    for (unsigned i = 0; i < TC_SLOTS; i++)
        if (tc_owner(tunnels[i].pid, tunnels[i].id, pid, id)) return &tunnels[i];
    return NULL;
}

/* Keep v2 clients working during an in-place upgrade. They already send
   their final route list and can own only one tunnel. */
static const char *legacy_plan(TunnelGroup *g, Tunnel *t, const TunnelConfig *node) {
    if (!node) return NULL;
    TunnelConfig *cfg = &g->member[t->slot].effective;
    *cfg = *node;
    for (unsigned i = 0; i < t->endpoints.count; i++) {
        TunnelRoute r = t->endpoints.routes[i];
        if (tc_dns_contains(cfg->dns, r.ip)) return "DNS conflicts with server endpoint";
        for (unsigned j = 0; j < cfg->count; j++) {
            TunnelRoute row = cfg->routes[j];
            if (row.ip == r.ip && row.prefix == 32 && row.via == TC_VIA)
                return "tunnel host conflicts with server endpoint";
        }
        if (!tc_insert(cfg, r)) return "route table full";
    }
    g->primary = (int)t->slot;
    return NULL;
}

/* All control operations are serialized. Stage the new topology, keep
   the old configuration for rollback, and publish it only after WFP
   commits the complete set of interfaces and exceptions. */
static const char *sync_group(Tunnel *candidate, const TunnelRequest *req, int hold) {
    TunnelGroup g = {.primary = -1};
    HoldMember members[TC_SLOTS];
    unsigned n = 0, changed[TC_SLOTS], done = 0;
    TunnelConfig stage[TC_SLOTS];
    int staged[TC_SLOTS] = {0};
    Tunnel *legacy = NULL;
    const TunnelPolicy *next = req && (!have_policy || req->policy.edit) ? &req->policy : &policy;
    uint32_t first = preferred;
    if (candidate && (!first || candidate->priority < first)) first = candidate->priority;
    for (unsigned i = 0; i < TC_SLOTS; i++) {
        Tunnel *t = &tunnels[i];
        if (!t->owner || t->closing) continue;
        if (t->legacy) legacy = t;
        TunnelMember *m = &g.member[i];
        m->node = t == candidate ? &req->config : t->active ? &t->node : NULL;
        m->endpoints = &t->endpoints;
        m->priority = t->priority;
    }
    const char *err = legacy ? legacy_plan(&g, legacy, g.member[legacy->slot].node)
                             : tc_group(&g, next, first);
    if (err) return err;
    for (unsigned i = 0; i < TC_SLOTS; i++) {
        TunnelMember *m = &g.member[i];
        if (m->endpoints)
            members[n++] = (HoldMember){tunnels[i].luid, m->node ? &m->effective : NULL, m->endpoints};
    }
    /* Keep the old WFP guard until every participating adapter is ready. */
    for (unsigned i = 0; i < TC_SLOTS; i++) {
        Tunnel *t = &tunnels[i];
        if (!t->active || !g.member[i].node || !tc_withdraw_dns(&stage[i], &t->applied, &g, i)) continue;
        int result = network_apply(i, &stage[i], t->primary);
        if (result != 1) {
            if (result < 0) t->closing = 1;
            err = "cannot release previous DNS route";
            goto rollback;
        }
        staged[i] = 1;
    }
    for (int pass = 0; pass < 2; pass++) for (unsigned i = 0; i < TC_SLOTS; i++) {
        Tunnel *t = &tunnels[i];
        TunnelMember *m = &g.member[i];
        if (!m->node || (t == candidate) != pass) continue;
        int primary = g.primary == (int)i;
        if (t != candidate && t->primary == primary && !memcmp(&t->applied, &m->effective, sizeof t->applied))
            continue;
        int result = network_apply(i, &m->effective, primary);
        if (result != 1) {
            if (result < 0) {
                t->closing = 1;
                if (!t->active && network_clear(i)) t->network = 0;
            }
            err = *network_report(i) ? network_report(i) : "network apply failed";
            goto rollback;
        }
        changed[done++] = i;
        if (!workers_alive(t)) {
            t->closing = 1;
            err = "packet pipe down";
            goto rollback;
        }
    }
    if (!hold_group(hold, members, n, next->defroute && g.primary < 0)) {
        err = "WFP policy change failed";
        goto rollback;
    }
    for (unsigned j = 0; j < done; j++) {
        unsigned i = changed[j];
        Tunnel *t = &tunnels[i];
        t->primary = g.primary == (int)i;
        t->applied = g.member[i].effective;
        t->active = 1;
        t->checked = GetTickCount();
        char detail[160];
        snprintf(detail, sizeof detail, "id=%lu priority=%u primary=%d routes=%u shadowed=%u",
                 t->id, t->priority, t->primary, t->applied.count, g.member[i].shadowed);
        slog(detail);
    }
    if (candidate) {
        candidate->node = req->config;
        preferred = first;
        if (first == candidate->priority) preferred_adapter = candidate->adapter->identity.guid;
        if (next != &policy) policy = *next;
        have_policy = 1;
    }
    if (!n) { preferred = 0; have_policy = 0; memset(&policy, 0, sizeof policy); }
    holding = hold;
    return NULL;
rollback: {
        DWORD error = GetLastError();
        while (done) {
            unsigned i = changed[--done];
            Tunnel *t = &tunnels[i];
            if (!t->active) {
                /* The new adapter must release its /32s before the old
                   owners can verify their DNS routes again. */
                t->closing = 1;
                if (network_clear(i)) t->network = 0;
                else slog("new adapter rollback requires cleanup");
            } else if (network_apply(i, staged[i] ? &stage[i] : &t->applied, t->primary) != 1) {
                t->closing = 1;
                slog("tunnel rollback requires cleanup");
            }
        }
        for (unsigned i = 0; i < TC_SLOTS; i++) {
            Tunnel *t = &tunnels[i];
            if (staged[i] && network_apply(i, &t->applied, t->primary) != 1) {
                t->closing = 1;
                slog("DNS rollback requires cleanup");
            }
        }
        SetLastError(error);
        return err;
    }
}

static int cleanup_pending(Tunnel *t, const char *detail) {
    DWORD error = GetLastError(), now = GetTickCount();
    /* Always record the first failure. The watchdog also runs before
       every client request, so don't let a stuck item fill svc.log. */
    if (!t->cleanup_attempts || now - t->cleanup_tick >= 30000) {
        char line[256];
        snprintf(line, sizeof line, "cleanup pending id=%lu slot=%u attempt=%lu %.160s",
                 t->id, t->slot, t->cleanup_attempts + 1, detail);
        slog(line);
        t->cleanup_tick = now;
    }
    t->cleanup_attempts++;
    t->last_attempt = now;
    SetLastError(error);
    return 0;
}

static int shutdown_tunnel(Tunnel *t, int keep_hold) {
    t->closing = 1;
    /* Guard the last disconnect before teardown, including split mode.
       A WFP failure must never strand a packet pump. sync_group retries
       the replacement while the previous WFP session remains installed. */
    int live = 0;
    for (unsigned i = 0; i < TC_SLOTS; i++)
        if (tunnels[i].active && !tunnels[i].closing) live++;
    if (keep_hold && !live && !hold_set(1, NULL)) slog("disconnect guard pending");
    holding = keep_hold;
    if (!stop_threads(t)) return cleanup_pending(t, "stage=worker-join");
    /* EndSession disconnects the link. Restore DNS, MTU and addresses
       while IP Helper still sees the interface. Always release the rings
       after the first attempt, even if a network operation needs retry. */
    int cleared = !t->network || network_clear(t->slot);
    DWORD error = GetLastError();
    if (t->ses) W.end(t->ses);
    t->ses = NULL;
    if (!cleared) {
        SetLastError(error);
        return cleanup_pending(t, network_report(t->slot));
    }
    t->network = t->active = t->primary = 0;
    if (SvcRun) {
        const char *err = sync_group(NULL, NULL, keep_hold);
        if (err) return cleanup_pending(t, err);
    }
    if (t->adapter) {
        t->adapter->busy = 0;
        t->adapter->last_use = GetTickCount64();
        if (t->adapter->forget) drop_adapter(t->adapter);
    }
    if (t->cleanup_attempts) {
        char line[96];
        snprintf(line, sizeof line, "cleanup complete id=%lu slot=%u retries=%lu",
                 t->id, t->slot, t->cleanup_attempts);
        slog(line);
    }
    release(&t->owner);
    memset(t, 0, sizeof *t);
    return 1;
}

static int shutdown_all(void) {
    int ok = 1;
    for (unsigned i = 0; i < TC_SLOTS; i++) if (tunnels[i].owner) tunnels[i].closing = 1;
    for (unsigned i = 0; i < TC_SLOTS; i++)
        if (tunnels[i].owner && !shutdown_tunnel(&tunnels[i], 0)) ok = 0;
    return ok && hold_set(0, NULL);
}

/* OPEN is also the client's DNS barrier: it resolves the new node as soon
   as we reply. Wait for any displaced session and its routes first, rather
   than letting a lookup race DAD and the next watchdog tick. */
static int refresh_lease(Tunnel *t, int periodic) {
    if (t->closing || !t->active) return 1;
    int rebound = InterlockedExchange(&t->rebound, 0);
    if (rebound) {
        AcquireSRWLockShared(&t->rings);
        int live = t->ses != NULL;
        ReleaseSRWLockShared(&t->rings);
        if (!live) return 0;
    } else if (!periodic || GetTickCount() - t->checked < 3000) return 1;
    t->checked = GetTickCount();
    if (network_refresh(t->slot, rebound)) return 1;
    slog(network_report(t->slot));
    slog("network refresh failed, reconnect required");
    return 0;
}

static void watchdog(void) {
    for (unsigned i = 0; i < TC_SLOTS; i++) {
        Tunnel *t = &tunnels[i];
        if (!t->owner) continue;
        if (t->cleanup_attempts && GetTickCount() - t->last_attempt <
            (t->cleanup_attempts < 4 ? 250U : 3000U)) continue;
        if (!t->closing) {
            const char *why = WaitForSingleObject(t->owner, 0) != WAIT_TIMEOUT ? "owner-exit" :
                              !workers_alive(t) ? "workers-stopped" :
                              !t->active && GetTickCount() - t->started > 90000 ? "setup-timeout" : NULL;
            if (why) {
                char detail[128];
                snprintf(detail, sizeof detail, "watchdog id=%lu slot=%u reason=%s", t->id, i, why);
                slog(detail);
                t->closing = 1;
            }
        }
        if (!refresh_lease(t, 1)) t->closing = 1;
        if (t->closing) shutdown_tunnel(t, holding);
    }
}

static const char *profile_change(DWORD pid, const TunnelRequest *req) {
    HANDLE caller = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
    if (!caller) return "owner unavailable";
    AdapterIdentity id;
    int valid = adapter_identity(caller, &req->profile, &id);
    CloseHandle(caller);
    if (!valid) return "invalid profile";
    Adapter *a = adapter_lookup(&id, 0);
    if (!a) return NULL;
    if (req->op == TC_RENAME) return rename_adapter(a, &id) ? NULL : "adapter rename failed";
    if (a->busy) a->forget = 1;
    else drop_adapter(a);
    return NULL;
}

static const char *on_cmd(DWORD pid, TunnelRequest *req) {
    if (req->hold > 1 || !pid) return "invalid control message";
    if (req->op == TC_STATUS) return NULL;
    int legacy = req->magic == TC_MAGIC_V2;
    Tunnel *t = lookup(pid, req->id), *empty = NULL;
    unsigned count = 0;
    for (unsigned i = 0; i < TC_SLOTS; i++) {
        Tunnel *other = &tunnels[i];
        if (!other->owner) { if (!empty) empty = other; continue; }
        count++;
        if (other->pid != pid || other->legacy != legacy) return "tunnel busy";
        if (req->op == TC_OPEN && (legacy || other->priority == req->profile.priority)) {
            if (other->closing) {
                SetLastError(ERROR_RETRY);
                return "tunnel cleanup pending";
            }
            return "tunnel busy";
        }
    }
    if (!legacy && (req->op == TC_RENAME || req->op == TC_FORGET)) return profile_change(pid, req);
    if (req->op == TC_CLOSE && !count) return NULL;
    if (req->op == TC_RESET) {
        if (count && !t) return "tunnel busy";
        holding = 0;
        return shutdown_all() ? NULL : "reset pending";
    }
    if (!req->id) return "missing tunnel id";
    if (req->op == TC_OPEN) {
        if (t || !empty || (!legacy && !req->profile.priority)) return "invalid or busy tunnel slot";
        t = empty;
        t->owner = OpenProcess(SYNCHRONIZE | PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
        if (!t->owner) return "owner unavailable";
        t->slot = (unsigned)(t - tunnels);
        t->pid = pid;
        t->id = req->id;
        t->priority = legacy ? 1 : req->profile.priority;
        t->legacy = legacy;
        const char *err = sync_group(NULL, NULL, req->hold || holding);
        if (err) {
            release(&t->owner);
            memset(t, 0, sizeof *t);
            return err;
        }
        if (!start_adapter(t, &req->profile)) {
            DWORD error = GetLastError();
            shutdown_tunnel(t, holding);
            SetLastError(error);
            return "cannot start Wintun";
        }
        for (unsigned i = 0; i < TC_SLOTS; i++) {
            if (!refresh_lease(&tunnels[i], 0)) {
                tunnels[i].closing = 1;
                shutdown_tunnel(t, holding);
                SetLastError(ERROR_RETRY);
                return "existing tunnel interrupted during adapter creation";
            }
        }
        /* Manual reconnect gets a fresh attempt ID. Restore the preferred
           profile's rank while other profiles are still online. */
        if (preferred && IsEqualGUID(&preferred_adapter, &t->adapter->identity.guid))
            t->priority = preferred;
        return NULL;
    }
    if (!t || t->closing) return "stale tunnel";
    if (req->op == TC_CLOSE) return shutdown_tunnel(t, req->hold) ? NULL : "cleanup pending";
    if (req->op == TC_CHECK) return t->active && workers_alive(t) ? NULL : "packet pipe down";
    if (req->op == TC_HOLD) return sync_group(NULL, NULL, req->hold);
    if (req->op == TC_ENDPOINTS) {
        if (t->active || t->prepared || req->config.count > TC_EXCLUDES) return "invalid endpoints";
        TunnelConfig endpoints = {0};
        for (unsigned i = 0; i < req->config.count; i++) {
            TunnelRoute r = req->config.routes[i];
            if (r.via != TC_SERVER || !tc_insert(&endpoints, r)) return "invalid server address";
        }
        t->endpoints = endpoints;
        const char *err = sync_group(NULL, NULL, holding);
        if (err) { memset(&t->endpoints, 0, sizeof t->endpoints); return err; }
        t->prepared = 1;
        if (!legacy && !network_prepare(t->slot, &endpoints)) {
            t->closing = 1;
            return "cannot prepare server routes";
        }
        return NULL;
    }
    if (req->op != TC_APPLY || (!legacy && !t->prepared) || !tc_valid(&req->config))
        return "invalid tunnel configuration";
    HANDLE waits[] = {t->stop, t->connected};
    if (WaitForMultipleObjects(2, waits, FALSE, 3000) != WAIT_OBJECT_0 + 1 ||
        !workers_alive(t)) return "packet pipe not ready";
    ULONG peer = 0;
    if (!req->core_pid || !GetNamedPipeClientProcessId(t->pipe, &peer) || peer != req->core_pid)
        return "unexpected packet pipe client";
    return sync_group(t, req, req->hold);
}

static void control(HANDLE pipe, TunnelRequest *req) {
    TunnelReply reply = {0};
    ULONG pid = 0;
    GetNamedPipeClientProcessId(pipe, &pid);
    AcquireSRWLockExclusive(&tunnel_lock);
    watchdog();
    SetLastError(0);
    const char *err = on_cmd(pid, req);
    Tunnel *t = lookup(pid, req->id);
    if (err) {
        reply.error = GetLastError();
        if (!reply.error) reply.error = ERROR_INVALID_DATA;
        snprintf(reply.message, sizeof reply.message, "%s (%lu)", err, (unsigned long)reply.error);
        slog(reply.message);
    } else if (t && (req->op == TC_APPLY || req->op == TC_CHECK)) {
        snprintf(reply.message, sizeof reply.message, "%s", network_report(t->slot));
        network_report_clear(t->slot);
    }
    reply.magic = req->magic;
    for (unsigned i = 0; i < TC_SLOTS; i++) {
        Tunnel *other = &tunnels[i];
        if (!other->owner) continue;
        if (!t) t = other;
        if (other->primary && !other->closing) reply.primary = other->id;
    }
    if (t) {
        reply.id = t->id;
        reply.active = t->active && !t->closing;
        reply.priority = t->priority;
    }
    reply.held = hold_active();
    ReleaseSRWLockExclusive(&tunnel_lock);
    DWORD written;
    WriteFile(pipe, &reply, req->magic == TC_MAGIC_V2 ? TC_V2_REPLY : sizeof reply, &written, NULL);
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
        TunnelRequest req = {0};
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
            if ((got == sizeof req && req.magic == TC_MAGIC) ||
                (got == TC_V2_REQUEST && req.magic == TC_MAGIC_V2)) control(p, &req);
            else {
                const char *response = "err update the Windows client";
                if (got == 4 && !memcmp(&req, "ping", 4)) response = "ok";
                if (got == 6 && !memcmp(&req, "status", 6)) {
#ifdef LOFT_PREVIOUS_FIXTURE
                    response = legacy_status;
#else
                    response = "status protocol=3";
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
    for (int attempt = 0; !shutdown_all(); attempt++) {
        report(SERVICE_STOP_PENDING);
        if (attempt >= 4) { slog("incomplete cleanup at stop"); break; }
        Sleep(200);
    }
    for (unsigned i = 0; i < LOFT_PROFILES; i++)
        if (!adapters[i].busy) drop_adapter(&adapters[i]);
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
