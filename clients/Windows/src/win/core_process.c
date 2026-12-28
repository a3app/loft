#include "common.h"

/* cmd_put appends one argument to a Windows command line in d, adding a
   space separator, wrapping the argument in quotes when it contains spaces,
   tabs or quotes, and escaping inner quotes with a backslash. Output is cut
   at cap characters and always stays NUL-terminated. */
static void cmd_put(wchar_t *d, int *len, int cap, const wchar_t *s) {
    int q = 0, i;
    if (!s) s = L"";
    for (i = 0; s[i]; i++)
        if (s[i] == L' ' || s[i] == L'\t' || s[i] == L'"') q = 1;
    if (*len && *len < cap - 1) d[(*len)++] = L' ';
    if (q && *len < cap - 1) d[(*len)++] = L'"';
    for (i = 0; s[i] && *len < cap - 1; i++) {
        if (s[i] == L'"' && *len < cap - 1) d[(*len)++] = L'\\';
        if (*len < cap - 1) d[(*len)++] = s[i];
    }
    if (q && *len < cap - 1) d[(*len)++] = L'"';
    d[*len] = 0;
}

/* RdArg is what core_start hands to reader_thread: the attempt ID and
   the read end of the child's output pipe. The thread frees it. */
typedef struct RdArg {
    int id;
    HANDLE pipe, proc;
    HWND target;
} RdArg;

/* reader_thread runs on its own thread for each loft-core process. It
   reads the child's stdout and stderr, splits the bytes into lines (dropping
   a trailing CR) and posts each non-empty line to the message window as
   WM_LOFT_STATUS with a heap copy that the receiver frees. Oversized status
   lines invalidate the attempt. WM_LOFT_EXIT is posted after EOF and exit. */
static DWORD WINAPI reader_thread(LPVOID arg) {
    RdArg *r = (RdArg *)arg;
    char line[8192];
    int n = 0, overflow = 0;
    if (!r) return 0;
    for (;;) {
        char tmp[256];
        DWORD got = 0;
        int i;
        if (!ReadFile(r->pipe, tmp, sizeof tmp, &got, NULL) || got == 0) break;
        for (i = 0; i < (int)got; i++) {
            char ch = tmp[i];
            if (ch != '\n' && n >= (int)sizeof line - 1) {
                overflow = 1;
                continue;
            }
            if (ch == '\n') {
                if (overflow) {
                    if (!memcmp(line, "STATUS ", 7)) TerminateProcess(r->proc, 1);
                    overflow = n = 0;
                    continue;
                }
                line[n] = 0;
                if (n > 0 && line[n - 1] == '\r') line[n - 1] = 0;
                if (line[0]) {
                    char *copy = dupstr(line);
                    if (copy && !PostMessageW(r->target, WM_LOFT_STATUS, (WPARAM)r->id, (LPARAM)copy)) free(copy);
                }
                n = 0;
            } else {
                line[n++] = ch;
            }
        }
    }
    WaitForSingleObject(r->proc, INFINITE);
    PostMessageW(r->target, WM_LOFT_EXIT, (WPARAM)r->id, 0);
    free(r);
    return 0;
}

/* core_start starts loft-core.exe for one session. with_tun makes the Go
   process use the service's packet pipe for this attempt. The
   profile key goes on the command line and every copy of it is wiped from
   memory right after use. The child is placed in a job object with
   kill-on-close, so it dies together with loft.exe. Returns 1 when the
   process is running. */
int core_start(Sess *s, const char *socks, int with_tun) {
    wchar_t exe[MAX_PATH], dir[MAX_PATH], cmd[32768], ipath[MAX_PATH];
    char ipath_u[MAX_PATH * 3];
    char pipe_name[96];
    LoftArgv av;
    SECURITY_ATTRIBUTES sa;
    STARTUPINFOW si;
    PROCESS_INFORMATION pi;
    JOBOBJECT_EXTENDED_LIMIT_INFORMATION lim;
    HANDLE rd = NULL, wr = NULL, nul = NULL, job = NULL;
    RdArg *ra;
    int i, len = 0;
    const char *key;
    wchar_t warg[1024];

    if (!s || s->profile < 0 || s->profile >= g.nprof) return 0;
    exe_file(exe, MAX_PATH, LOFT_CORE_PATH);
    if (GetFileAttributesW(exe) == INVALID_FILE_ATTRIBUTES) {
        s->phase = PH_ERR;
        journal_add(loft_t("err.core"));
        tray_update();
        redraw_all();
        return 0;
    }
    /* 1. Find the per-profile instance file %APPDATA%\loft\sessions\<id>.
          The core keeps its state there between runs. */
    exe_dir(dir, MAX_PATH);
    {
        wchar_t sdir[MAX_PATH];
        char idname[LOFT_ID + 8];
        wchar_t wid[LOFT_ID + 8];
        wchar_t root[MAX_PATH];
        store_root(root, MAX_PATH);
        path_join(sdir, MAX_PATH, root, L"sessions");
        CreateDirectoryW(sdir, NULL);
        snprintf(idname, sizeof idname, "%s", g.prof[s->profile].id);
        widen(idname, wid, LOFT_ID + 8);
        path_join(ipath, MAX_PATH, sdir, wid);
    }
    narrow(ipath, ipath_u, (int)sizeof ipath_u);
    /* 2. Build the argument list and turn it into one quoted command line. */
    snprintf(pipe_name, sizeof pipe_name, "\\\\.\\pipe\\loft-tun-%lu-%lu", GetCurrentProcessId(), (unsigned long)s->id);
    key = g.key[s->profile];
    if (!loft_build_argv(&av, "loft-core.exe", &g.prof[s->profile], key, socks, with_tun ? pipe_name : NULL, ipath_u))
        return 0;
    cmd[0] = 0;
    for (i = 0; i < av.n; i++) {
        widen(av.store[i], warg, 1024);
        if (i == 0) cmd_put(cmd, &len, 32768, exe);
        else cmd_put(cmd, &len, 32768, warg);
        loft_wipe(warg, sizeof warg);
    }
    for (i = 0; i < av.n; i++) loft_wipe(av.store[i], sizeof av.store[i]);
    cmd_put(cmd, &len, 32768, L"-managed");
    swprintf(warg, 1024, L"-retry=%d", s->retry_n);
    cmd_put(cmd, &len, 32768, warg);
    if (!with_tun && g.prefs.ext_ip && loft_starts(socks, "127.0.0.1:")) {
        cmd_put(cmd, &len, 32768, L"-socks-ip-url");
        widen(*g.prefs.ext_ip_url ? g.prefs.ext_ip_url : "https://api.ipify.org", warg, 1024);
        cmd_put(cmd, &len, 32768, warg);
        s->ext_busy = 1;
    }
    if (with_tun) {
        const char *ips[] = {s->ips.node, s->ips.edge};
        for (int j = 0; j < 2; j++) {
            if (!ips[j][0]) continue;
            cmd_put(cmd, &len, 32768, j ? L"-edge-ipv4" : L"-node-ipv4");
            widen(ips[j], warg, 1024);
            cmd_put(cmd, &len, 32768, warg);
        }
    }
    if (len >= 32767) {
        loft_wipe(cmd, sizeof cmd);
        return 0;
    }
    /* 3. One inheritable pipe receives both stdout and stderr; stdin is NUL. */
    memset(&sa, 0, sizeof sa);
    sa.nLength = sizeof sa;
    sa.bInheritHandle = TRUE;
    if (!CreatePipe(&rd, &wr, &sa, 0)) {
        loft_wipe(cmd, sizeof cmd);
        return 0;
    }
    SetHandleInformation(rd, HANDLE_FLAG_INHERIT, 0);
    nul = CreateFileW(L"NUL", GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE, &sa, OPEN_EXISTING, 0, NULL);
    memset(&si, 0, sizeof si);
    si.cb = sizeof si;
    si.dwFlags = STARTF_USESTDHANDLES | STARTF_USESHOWWINDOW;
    si.wShowWindow = SW_HIDE;
    si.hStdInput = nul;
    si.hStdOutput = wr;
    si.hStdError = wr;
    /* 4. Start the child suspended so it is inside the job object before it
          runs any code, then resume it. */
    memset(&pi, 0, sizeof pi);
    if (!CreateProcessW(exe, cmd, NULL, NULL, TRUE, CREATE_NO_WINDOW | CREATE_SUSPENDED | CREATE_UNICODE_ENVIRONMENT, NULL, dir, &si, &pi)) {
        journal_add("loft-core");
        CloseHandle(rd);
        CloseHandle(wr);
        if (nul != INVALID_HANDLE_VALUE) CloseHandle(nul);
        loft_wipe(cmd, sizeof cmd);
        s->phase = PH_ERR;
        return 0;
    }
    loft_wipe(cmd, sizeof cmd);
    CloseHandle(wr);
    if (nul != INVALID_HANDLE_VALUE) CloseHandle(nul);
    job = CreateJobObjectW(NULL, NULL);
    memset(&lim, 0, sizeof lim);
    lim.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
    ra = (RdArg *)malloc(sizeof *ra);
    if (!ra || !job || !SetInformationJobObject(job, JobObjectExtendedLimitInformation, &lim, sizeof lim) ||
        !AssignProcessToJobObject(job, pi.hProcess)) goto failed;
    ra->id = (int)s->id;
    ra->pipe = rd;
    ra->proc = pi.hProcess;
    ra->target = g.msg;
    s->rd_thread = CreateThread(NULL, 0, reader_thread, ra, 0, NULL);
    if (!s->rd_thread) goto failed;
    s->proc = pi.hProcess;
    s->job = job;
    s->out_r = rd;
    s->phase = PH_CONNECTING;
    s->up_since = 0;
    if (ResumeThread(pi.hThread) == (DWORD)-1) {
        CloseHandle(pi.hThread);
        return 0; /* caller terminates and the reader delivers exit */
    }
    CloseHandle(pi.hThread);
    tray_update();
    redraw_all();
    return 1;
failed:
    free(ra);
    TerminateProcess(pi.hProcess, 1);
    CloseHandle(pi.hThread);
    CloseHandle(pi.hProcess);
    CloseHandle(rd);
    if (job) CloseHandle(job);
    return 0;
}
