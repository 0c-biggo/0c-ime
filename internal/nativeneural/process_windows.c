#ifdef _WIN32
#include "transport.h"
#include "child_windows.h"
#include <bcrypt.h>
#include <stdio.h>
#include <string.h>
#include <wchar.h>

#pragma comment(lib,"bcrypt.lib")

typedef struct {
    HANDLE pipe;
    OVERLAPPED op;
    bool pending;
} stream;

struct zc_process {
    HANDLE process;
    stream reader, writer;
    // 非同步寫入的記憶體不能在下一鍵整理佇列時移動。
    uint8_t chunk[65536];
    DWORD sending;
};

int64_t zc_monotonic_ns(void) {
    LARGE_INTEGER t,hz;
    QueryPerformanceFrequency(&hz);
    QueryPerformanceCounter(&t);
    return (t.QuadPart/hz.QuadPart)*1000000000+(t.QuadPart%hz.QuadPart)*1000000000/hz.QuadPart;
}

static bool missing_path(DWORD error) {
    return error==ERROR_FILE_NOT_FOUND || error==ERROR_PATH_NOT_FOUND;
}

bool zc_executable_missing(const char *path) {
    wchar_t *name=zc_wide(path);
    if (!name) return false;
    bool missing=GetFileAttributesW(name)==INVALID_FILE_ATTRIBUTES && missing_path(GetLastError());
    free(name);
    return missing;
}

static void close_handle(HANDLE h) {
    if (h && h!=INVALID_HANDLE_VALUE) CloseHandle(h);
}

static void close_stream(stream *s) {
    if (s->pending) {
        DWORD ignored;
        CancelIoEx(s->pipe,&s->op);
        GetOverlappedResult(s->pipe,&s->op,&ignored,TRUE);
    }
    close_handle(s->pipe);
    close_handle(s->op.hEvent);
}

void zc_process_close(zc_process *p) {
    if (p->process) {
        if (WaitForSingleObject(p->process,0)==WAIT_TIMEOUT) TerminateProcess(p->process,1);
        WaitForSingleObject(p->process,INFINITE);
        CloseHandle(p->process);
    }
    close_stream(&p->reader);
    close_stream(&p->writer);
    free(p);
}

bool zc_process_dead(const zc_process *p) {
    return WaitForSingleObject(p->process,0)!=WAIT_TIMEOUT;
}

// 父端以 overlapped I/O 等待，子端使用一般阻塞的 stdin/stdout。
static bool connect_pipe(HANDLE *pipe, bool input, HANDLE *child, SECURITY_ATTRIBUTES *inherit) {
    unsigned long nonce[4];
    if (BCryptGenRandom(NULL,(PUCHAR)nonce,sizeof(nonce),BCRYPT_USE_SYSTEM_PREFERRED_RNG)!=0) return false;
    wchar_t name[80];
    swprintf(name,80,L"\\\\.\\pipe\\0c-neural-%08lx%08lx%08lx%08lx",nonce[0],nonce[1],nonce[2],nonce[3]);
    DWORD mode=input ? PIPE_ACCESS_INBOUND : PIPE_ACCESS_OUTBOUND;
    *pipe=CreateNamedPipeW(name,mode|FILE_FLAG_OVERLAPPED|FILE_FLAG_FIRST_PIPE_INSTANCE,
        PIPE_TYPE_BYTE|PIPE_REJECT_REMOTE_CLIENTS,1,65536,65536,0,NULL);
    if (*pipe==INVALID_HANDLE_VALUE) return false;
    *child=CreateFileW(name,input ? GENERIC_WRITE : GENERIC_READ,0,inherit,OPEN_EXISTING,0,NULL);
    return *child!=INVALID_HANDLE_VALUE;
}

bool zc_spawn_stdio(const wchar_t *exe, wchar_t *cmd, HANDLE *process, HANDLE *reader, HANDLE *writer, bool *missing) {
    *reader=*writer=*process=NULL;
    SECURITY_ATTRIBUTES sa={sizeof(sa),NULL,TRUE};
    HANDLE handles[3]={0};
    STARTUPINFOEXW info={0};
    PROCESS_INFORMATION proc={0};
    SIZE_T bytes=0;
    bool ok=false, initialized=false;
    if (!connect_pipe(writer,false,&handles[0],&sa) ||
        !connect_pipe(reader,true,&handles[1],&sa)) goto done;
    handles[2]=CreateFileW(L"NUL",GENERIC_WRITE,FILE_SHARE_READ|FILE_SHARE_WRITE,&sa,OPEN_EXISTING,0,NULL);
    if (handles[2]==INVALID_HANDLE_VALUE) goto done;
    info.StartupInfo.cb=sizeof(info);
    info.StartupInfo.dwFlags=STARTF_USESTDHANDLES;
    info.StartupInfo.hStdInput=handles[0];
    info.StartupInfo.hStdOutput=handles[1];
    info.StartupInfo.hStdError=handles[2];
    InitializeProcThreadAttributeList(NULL,1,0,&bytes);
    info.lpAttributeList=malloc(bytes);
    if (!info.lpAttributeList || !InitializeProcThreadAttributeList(info.lpAttributeList,1,0,&bytes)) goto done;
    initialized=true;
    if (!UpdateProcThreadAttribute(info.lpAttributeList,0,PROC_THREAD_ATTRIBUTE_HANDLE_LIST,
                                   handles,sizeof(handles),NULL,NULL)) goto done;
    if (!CreateProcessW(exe,cmd,NULL,NULL,TRUE,EXTENDED_STARTUPINFO_PRESENT|CREATE_NO_WINDOW,
                        NULL,NULL,&info.StartupInfo,&proc)) {
        *missing=missing_path(GetLastError());
        goto done;
    }
    *process=proc.hProcess;
    CloseHandle(proc.hThread);
    ok=true;
done:
    for (int i=0; i<3; ++i) close_handle(handles[i]);
    if (initialized) DeleteProcThreadAttributeList(info.lpAttributeList);
    free(info.lpAttributeList);
    if (!ok) {
        close_handle(*reader);
        close_handle(*writer);
        *reader=*writer=NULL;
    }
    return ok;
}

zc_process *zc_process_start(const zc_worker_config *cfg, bool *missing) {
    wchar_t *exe=zc_wide(cfg->exe), *model=zc_wide(cfg->model);
    wchar_t *cmd=malloc(32768*sizeof(*cmd));
    zc_process *p=NULL;
    // 路徑限檔案名稱，不接受能終止引號的字元或結尾反斜線。
    if (exe && model && cmd && *exe && *model && !wcschr(exe,L'"') && !wcschr(model,L'"') &&
        exe[wcslen(exe)-1]!=L'\\' && model[wcslen(model)-1]!=L'\\' &&
        swprintf(cmd,32768,L"\"%ls\" --model \"%ls\" --threads %u --prefix-rows %u",
                 exe,model,cfg->threads,cfg->punctuation ? 0u : 160u)>0) {
        p=calloc(1,sizeof(*p));
        if (p) {
            p->reader.op.hEvent=CreateEventW(NULL,TRUE,FALSE,NULL);
            p->writer.op.hEvent=CreateEventW(NULL,TRUE,FALSE,NULL);
            if (!p->reader.op.hEvent || !p->writer.op.hEvent ||
                !zc_spawn_stdio(exe,cmd,&p->process,&p->reader.pipe,&p->writer.pipe,missing)) {
                zc_process_close(p);
                p=NULL;
            }
        }
    }
    free(cmd);
    free(model);
    free(exe);
    return p;
}

// 逾時只結束本次等待。舊的讀寫仍屬於原本那一框，由下一次呼叫接續。
static int finish_io(stream *s, DWORD *n) {
    if (!GetOverlappedResult(s->pipe,&s->op,n,FALSE))
        return GetLastError()==ERROR_IO_INCOMPLETE ? 0 : -1;
    s->pending=false;
    return *n ? 1 : -1;
}

int zc_process_io(zc_process *p, uint8_t *in, size_t need, size_t *received,
                  const uint8_t *out, size_t size, size_t *written, int ms) {
    DWORD n;
    stream *r=&p->reader,*w=&p->writer;
    if (!r->pending) {
        ResetEvent(r->op.hEvent);
        if (ReadFile(r->pipe,in+*received,(DWORD)(need-*received),&n,&r->op)) {
            *received+=n;
            return n ? 1 : -1;
        }
        if (GetLastError()!=ERROR_IO_PENDING) return -1;
        r->pending=true;
    } else {
        int rc=finish_io(r,&n);
        if (rc<0) return -1;
        if (rc>0) { *received+=n; return 1; }
    }
    if (w->pending) {
        int rc=finish_io(w,&n);
        if (rc<0 || (rc && n!=p->sending)) return -1;
    }
    if (!w->pending && *written<size) {
        size_t left=size-*written;
        p->sending=left>sizeof(p->chunk) ? sizeof(p->chunk) : (DWORD)left;
        memcpy(p->chunk,out+*written,p->sending);
        ResetEvent(w->op.hEvent);
        if (WriteFile(w->pipe,p->chunk,p->sending,&n,&w->op)) {
            *written+=n;
            return n ? 1 : -1;
        }
        if (GetLastError()!=ERROR_IO_PENDING) return -1;
        w->pending=true;
        *written+=p->sending;
    }
    HANDLE events[]={r->op.hEvent,w->op.hEvent};
    DWORD result=WaitForMultipleObjects(w->pending ? 2 : 1,events,FALSE,(DWORD)ms);
    if (result==WAIT_TIMEOUT) return 0;
    return result==WAIT_FAILED ? -1 : 1;
}
#endif
