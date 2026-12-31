#include "common.h"

/* Quote every argument. Double backslashes before a literal quote or the
   closing delimiter so a path cannot merge with the following flag. */
static void cmd_put(wchar_t *d, int *len, int cap, const wchar_t *s) {
    if (*len && *len < cap-1) d[(*len)++] = L' ';
    if (*len < cap-1) d[(*len)++] = L'"';
    while (*len < cap-1) {
        size_t slashes = wcsspn(s, L"\\");
        s += slashes;
        if (!*s || *s == L'"') slashes *= 2;
        if (*s == L'"') slashes++;
        for (size_t i = 0; i < slashes && *len < cap-1; i++) d[(*len)++] = L'\\';
        if (!*s) break;
        if (*len < cap-1) d[(*len)++] = *s++;
    }
    if (*len < cap-1) d[(*len)++] = L'"';
    d[*len] = 0;
}

/* RdArg is what core_start hands to reader_thread: the attempt ID and
   the read end of the child's output pipe. The thread frees it. */
typedef struct RdArg {
    int id;
    HANDLE pipe, proc;
    HWND target;
    char secret[LOFT_KEY]; /* only for redacting output of this child */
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
                /* A short password can also be a substring of the status
                   protocol. Filter the free-form message without dropping
                   structural fields such as state, IP or route counters. */
                int state = loft_starts(line, "STATUS ");
                char *msg = state ? strstr(line, " msg=") : NULL;
                if (msg && strstr(msg+5, r->secret)) msg[5] = 0;
                if (line[0] && (state || !strstr(line, r->secret))) {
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
    loft_wipe(r, sizeof *r);
    free(r);
    return 0;
}

/* Write the key before launch. The pipe holds the entire bounded secret.
   Only this child inherits its read end and the output writer. */
static int start_child(wchar_t *exe, wchar_t *cmd, wchar_t *dir, HANDLE output,
                       PROCESS_INFORMATION *pi, const char *key, HANDLE *control) {
    HANDLE input = NULL, writer = NULL;
    SECURITY_ATTRIBUTES sa = {sizeof sa, NULL, TRUE};
    STARTUPINFOEXW si = {0};
    SIZE_T size = 0;
    DWORD sent = 0, len = (DWORD)strlen(key);
    if (!len || !CreatePipe(&input, &writer, &sa, 4096)) return 0;
    wchar_t arg[32];
    int used = (int)wcslen(cmd);
    swprintf(arg, ARRAYSIZE(arg), L"-token-size=%lu", len);
    cmd_put(cmd, &used, 32768, arg);
    int ok = used < 32767 && SetHandleInformation(writer, HANDLE_FLAG_INHERIT, 0) &&
             WriteFile(writer, key, len, &sent, NULL) && sent == len;
    HANDLE keep[] = {input, output};
    InitializeProcThreadAttributeList(NULL, 1, 0, &size);
    si.lpAttributeList = malloc(size);
    if (ok && si.lpAttributeList && InitializeProcThreadAttributeList(si.lpAttributeList, 1, 0, &size)) {
        si.StartupInfo.cb = sizeof si;
        si.StartupInfo.dwFlags = STARTF_USESTDHANDLES | STARTF_USESHOWWINDOW;
        si.StartupInfo.wShowWindow = SW_HIDE;
        si.StartupInfo.hStdInput = input;
        si.StartupInfo.hStdOutput = si.StartupInfo.hStdError = output;
        ok = UpdateProcThreadAttribute(si.lpAttributeList, 0, PROC_THREAD_ATTRIBUTE_HANDLE_LIST,
                                       keep, sizeof keep, NULL, NULL) &&
             CreateProcessW(exe, cmd, NULL, NULL, TRUE, EXTENDED_STARTUPINFO_PRESENT | CREATE_NO_WINDOW |
                            CREATE_SUSPENDED | CREATE_UNICODE_ENVIRONMENT, NULL, dir, &si.StartupInfo, pi);
        DeleteProcThreadAttributeList(si.lpAttributeList);
    } else ok = 0;
    free(si.lpAttributeList);
    CloseHandle(input);
    if (ok) *control = writer;
    else CloseHandle(writer);
    return ok;
}

/* core_start starts loft-core.exe for one session. with_tun makes the Go
   process use the service's packet pipe for this attempt. The child reads
   its key from stdin. The log reader keeps a copy for redaction until the
   child exits. The child is placed in a job object with
   kill-on-close, so it dies together with loft.exe. Returns 1 when the
   process is running. */
int core_start(Sess *s, const char *socks, int with_tun) {
    wchar_t exe[MAX_PATH], dir[MAX_PATH], cmd[32768], ipath[MAX_PATH];
    char ipath_u[MAX_PATH * 3];
    char pipe_name[96];
    LoftArgv av;
    SECURITY_ATTRIBUTES sa;
    PROCESS_INFORMATION pi;
    JOBOBJECT_EXTENDED_LIMIT_INFORMATION lim;
    HANDLE rd = NULL, wr = NULL, job = NULL;
    RdArg *ra;
    int i, len = 0;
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
    if (!loft_build_argv(&av, "loft-core.exe", &g.prof[s->profile], socks, with_tun ? pipe_name : NULL, ipath_u))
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
    /* 3. One inheritable pipe receives both stdout and stderr. */
    memset(&sa, 0, sizeof sa);
    sa.nLength = sizeof sa;
    sa.bInheritHandle = TRUE;
    if (!CreatePipe(&rd, &wr, &sa, 0)) {
        loft_wipe(cmd, sizeof cmd);
        return 0;
    }
    ra = calloc(1, sizeof *ra);
    if (!ra || !key_load(g.prof[s->profile].id, ra->secret, sizeof ra->secret) ||
        !start_child(exe, cmd, dir, wr, &pi, ra->secret, &s->control)) {
        journal_add("Cannot read the profile key or start loft-core");
        if (ra) loft_wipe(ra, sizeof *ra);
        free(ra);
        CloseHandle(rd);
        CloseHandle(wr);
        loft_wipe(cmd, sizeof cmd);
        s->phase = PH_ERR;
        return 0;
    }
    loft_wipe(cmd, sizeof cmd);
    CloseHandle(wr);
    job = CreateJobObjectW(NULL, NULL);
    memset(&lim, 0, sizeof lim);
    lim.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
    if (!job || !SetInformationJobObject(job, JobObjectExtendedLimitInformation, &lim, sizeof lim) ||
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
    CloseHandle(s->control);
    s->control = NULL;
    loft_wipe(ra, sizeof *ra);
    free(ra);
    TerminateProcess(pi.hProcess, 1);
    CloseHandle(pi.hThread);
    CloseHandle(pi.hProcess);
    CloseHandle(rd);
    if (job) CloseHandle(job);
    return 0;
}

/* Each surviving core receives at most one handoff, well within the
   capacity of its private stdin pipe, even before it reads the key. */
int core_socks(Sess *s, const char *address) {
    char line[96];
    DWORD sent;
    int n = snprintf(line, sizeof line, "socks %s\n", address);
    return s->control && n > 0 && n < (int)sizeof line &&
           WriteFile(s->control, line, (DWORD)n, &sent, NULL) && sent == (DWORD)n;
}
