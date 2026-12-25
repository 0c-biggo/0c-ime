#include "pipes.h"
#include "win_path.h"
#include "product.h"
#include <sddl.h>
#include <wchar.h>

// 每個實例只有一筆進行中的 Connect、Read 或 Write，直到取回完成通知才釋放緩衝區。
typedef struct instance {
    OVERLAPPED op;
    HANDLE pipe, writer; // API 的輸出使用獨立管道
    zc_ipc_client *client;
    bool retired;
    const wchar_t *path;
    struct instance *next, **link;
} instance;

struct zc_pipes {
    zc_service *service;
    zc_ipc_server *server;
    HANDLE port;
    PSECURITY_DESCRIPTOR sd;
    wchar_t *names[2];
    instance *head;
};

static LPWSTR current_sid(void) {
    HANDLE token;
    if (!OpenProcessToken(GetCurrentProcess(),TOKEN_QUERY,&token)) return NULL;
    DWORD n=0;
    GetTokenInformation(token,TokenUser,NULL,0,&n);
    TOKEN_USER *user=n ? malloc(n) : NULL;
    LPWSTR sid=NULL;
    if (user && GetTokenInformation(token,TokenUser,user,n,&n))
        ConvertSidToStringSidW(user->User.Sid,&sid);
    CloseHandle(token);
    free(user);
    return sid;
}

char *zc_pipe_name(bool legacy) {
    LPWSTR sid=current_sid();
    if (!sid) return NULL;
    if (sid[0]==L'S') sid[0]=L's';
    wchar_t name[256];
    int n=swprintf(name,256,L"%hs-%ls",legacy ? "\\\\.\\pipe\\zuin" : ZC_PRODUCT_WINDOWS_PIPE,sid);
    LocalFree(sid);
    return n>0 ? zc_utf8(name) : NULL;
}

static PSECURITY_DESCRIPTOR descriptor(void) {
    LPWSTR sid=current_sid();
    if (!sid) return NULL;
    // 與 transport_windows.go 共用本人、AppContainer 和低完整性宿主的存取規則。
    wchar_t sddl[512];
    int len=swprintf(sddl,512,L"D:P(A;;GA;;;%ls)(A;;GRGW;;;S-1-15-2-1)(A;;GRGW;;;S-1-15-2-2)S:(ML;;NW;;;LW)",sid);
    LocalFree(sid);
    PSECURITY_DESCRIPTOR sd=NULL;
    if (len<=0 || !ConvertStringSecurityDescriptorToSecurityDescriptorW(sddl,SDDL_REVISION_1,&sd,NULL))
        return NULL;
    return sd;
}

static bool local_name(const char *path) {
    static const char prefix[]="\\\\.\\pipe\\";
    return path && !_strnicmp(path,prefix,sizeof(prefix)-1) && path[sizeof(prefix)-1];
}

bool zc_pipes_serving(const char *path) {
    if (!local_name(path)) return false;
    wchar_t *name=zc_wide(path);
    if (!name) return false;
    HANDLE file=CreateFileW(name,GENERIC_READ|GENERIC_WRITE,0,NULL,OPEN_EXISTING,
                            SECURITY_SQOS_PRESENT|SECURITY_IDENTIFICATION,NULL);
    bool running=file!=INVALID_HANDLE_VALUE || GetLastError()==ERROR_PIPE_BUSY;
    if (file!=INVALID_HANDLE_VALUE) CloseHandle(file);
    free(name);
    return running;
}

static void release(instance *c) {
    *c->link=c->next;
    if (c->next) c->next->link=c->link;
    if (c->writer) CloseHandle(c->writer);
    CloseHandle(c->pipe);
    zc_ipc_disconnect(c->client);
    free(c);
}

static bool accept_next(zc_pipes *p, const wchar_t *name, bool first) {
    SECURITY_ATTRIBUTES sa={sizeof(sa),p->sd,FALSE};
    DWORD flags=PIPE_ACCESS_DUPLEX|FILE_FLAG_OVERLAPPED;
    if (first) flags|=FILE_FLAG_FIRST_PIPE_INSTANCE;
    instance *c=calloc(1,sizeof(*c));
    if (!c) return false;
    c->path=name;
    c->pipe=CreateNamedPipeW(name,flags,PIPE_TYPE_BYTE|PIPE_READMODE_BYTE|PIPE_WAIT|PIPE_REJECT_REMOTE_CLIENTS,
                             PIPE_UNLIMITED_INSTANCES,65536,65536,0,&sa);
    if (c->pipe==INVALID_HANDLE_VALUE) { free(c); return false; }
    c->link=&p->head;
    c->next=p->head;
    if (c->next) c->next->link=&c->next;
    p->head=c;
    if (CreateIoCompletionPort(c->pipe,p->port,(ULONG_PTR)c,0)) {
        if (ConnectNamedPipe(c->pipe,&c->op)) return true;
        DWORD err=GetLastError();
        if (err==ERROR_IO_PENDING) return true;
        // 用戶端可在建立實例與發出 Connect 之間先連上或已離線，此時系統不送通知。
        if ((err==ERROR_PIPE_CONNECTED || err==ERROR_NO_DATA) &&
            PostQueuedCompletionStatus(p->port,0,(ULONG_PTR)c,&c->op)) return true;
    }
    release(c);
    return false;
}

static bool queue_io(instance *c) {
    zc_ipc_io io=zc_ipc_buffer(c->client);
    if (!io.size || io.size>MAXDWORD) return false;
    ZeroMemory(&c->op,sizeof(c->op));
    BOOL ok=io.writing ? WriteFile(c->writer ? c->writer : c->pipe,io.data,(DWORD)io.size,NULL,&c->op) :
                         ReadFile(c->pipe,io.data,(DWORD)io.size,NULL,&c->op);
    return ok || GetLastError()==ERROR_IO_PENDING;
}

// 監聽結果要早於第一個 health。接入完成埠前先處理啟動回報，之後與桌面請求依序處理。
static bool handshake(instance *c, zc_api_status *status) {
    ULONGLONG start=GetTickCount64();
    while (!status->state || zc_ipc_buffer(c->client).writing) {
        ULONGLONG elapsed=GetTickCount64()-start;
        if (elapsed>=3000) return false;
        zc_ipc_io io=zc_ipc_buffer(c->client);
        if (!queue_io(c)) return false;
        HANDLE pipe=io.writing ? c->writer : c->pipe;
        DWORD n;
        if (!GetOverlappedResultEx(pipe,&c->op,&n,(DWORD)(3000-elapsed),FALSE)) {
            CancelIoEx(pipe,&c->op);
            GetOverlappedResult(pipe,&c->op,&n,TRUE);
            return false;
        }
        if (!n || !zc_ipc_advance(c->client,n)) return false;
    }
    return true;
}

bool zc_pipes_attach_api(zc_pipes *p, void *reader, void *writer, zc_api_status *status) {
    instance *c=calloc(1,sizeof(*c));
    if (!c) { CloseHandle(reader); CloseHandle(writer); return false; }
    c->pipe=reader;
    c->writer=writer;
    c->link=&p->head;
    c->next=p->head;
    if (c->next) c->next->link=&c->next;
    p->head=c;
    c->client=zc_ipc_connect_api(p->server,status);
    if (c->client && handshake(c,status) &&
        CreateIoCompletionPort(reader,p->port,(ULONG_PTR)c,0) &&
        CreateIoCompletionPort(writer,p->port,(ULONG_PTR)c,0) && queue_io(c)) return true;
    release(c);
    return false;
}

static bool step(zc_pipes *p, DWORD timeout) {
    OVERLAPPED *op=NULL;
    DWORD n=0;
    ULONG_PTR key;
    BOOL ok=GetQueuedCompletionStatus(p->port,&n,&key,&op,timeout);
    if (!op) return !ok && GetLastError()==WAIT_TIMEOUT;
    instance *c=(instance *)key;
    if (c->retired) { release(c); return true; }
    if (!c->client) {
        if (!accept_next(p,c->path,false)) { release(c); return false; }
        if (ok) c->client=zc_ipc_connect(p->server);
        ok=c->client!=NULL;
    } else if (ok) ok=n && zc_ipc_advance(c->client,n);
    if (!ok || !queue_io(c)) release(c);
    return true;
}

void zc_pipes_close(zc_pipes *p) {
    if (!p) return;
    for (instance *c=p->head; c; c=c->next) {
        CancelIoEx(c->pipe,&c->op);
        if (c->writer) CancelIoEx(c->writer,&c->op);
    }
    while (p->head) {
        OVERLAPPED *op=NULL;
        DWORD n;
        ULONG_PTR key;
        GetQueuedCompletionStatus(p->port,&n,&key,&op,INFINITE);
        if (op) release((instance *)key);
    }
    if (p->port) CloseHandle(p->port);
    if (p->sd) LocalFree(p->sd);
    free(p->names[0]);
    free(p->names[1]);
    free(p);
}

zc_pipes *zc_pipes_open(zc_service *s, const char *path, const char *legacy) {
    if (!s || !local_name(path) || (legacy && *legacy && !local_name(legacy))) return NULL;
    zc_pipes *p=calloc(1,sizeof(*p));
    if (!p) return NULL;
    p->service=s;
    p->server=zc_service_server(s);
    p->sd=descriptor();
    p->port=CreateIoCompletionPort(INVALID_HANDLE_VALUE,NULL,0,1);
    p->names[0]=zc_wide(path);
    if (legacy && *legacy) p->names[1]=zc_wide(legacy);
    if (!p->sd || !p->port || !p->names[0] || !accept_next(p,p->names[0],true) ||
        (legacy && *legacy && (!p->names[1] || !accept_next(p,p->names[1],true)))) {
        zc_pipes_close(p);
        return NULL;
    }
    return p;
}

zc_pipes_state zc_pipes_step(zc_pipes *p, unsigned timeout_ms, int64_t unix_seconds, zc_store_status *saved) {
    zc_pipes_state state=ZC_PIPES_RUNNING;
    if (!step(p,timeout_ms)) state=ZC_PIPES_ERROR;
    else if (zc_ipc_ready(p->server)) state=ZC_PIPES_DRAINED;
    if (state==ZC_PIPES_DRAINED) {
        // 交接失敗仍保留兩個監聽實例。舊連線只剩待讀取的請求，取消後待完成通知回收。
        for (instance *c=p->head; c; c=c->next) {
            if (!c->client || c->retired || c->writer) continue;
            c->retired=true;
            CancelIoEx(c->pipe,&c->op);
        }
    }
    zc_store_status result=zc_service_flush(p->service,unix_seconds,state!=ZC_PIPES_RUNNING);
    if (saved) *saved=result;
    if (state==ZC_PIPES_DRAINED && result!=ZC_STORE_OK) {
        zc_ipc_resume(p->server);
        return ZC_PIPES_RUNNING;
    }
    return state;
}
