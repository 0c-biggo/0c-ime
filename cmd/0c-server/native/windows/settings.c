#include "settings_file.h"
#include "settings.h"
#include "win_path.h"
#include "product.h"
#include <stdio.h>
#include <wchar.h>

static bool parents(wchar_t *path) {
    for (wchar_t *p=path; *p; ++p) if (*p==L'\\' || *p==L'/') *p=L'\\';
    wchar_t *start=path;
    if (path[0]==L'\\' && path[1]==L'\\') {
        wchar_t *server=wcschr(path+2,L'\\');
        start=server ? wcschr(server+1,L'\\') : NULL;
        if (!start) return false;
        ++start;
    }
    for (wchar_t *p=start; *p; ++p) if (*p==L'\\' && p!=path && p[-1]!=L':') {
        *p=0;
        BOOL ok=CreateDirectoryW(path,NULL);
        DWORD error=GetLastError();
        *p=L'\\';
        if (!ok && error!=ERROR_ALREADY_EXISTS) return false;
    }
    return true;
}

bool zc_make_parents(const char *path) {
    wchar_t *w=zc_wide(path);
    bool ok=w && parents(w);
    free(w);
    return ok;
}

static bool write_all(HANDLE out, const char *data, size_t n) {
    while (n) {
        DWORD written;
        if (!WriteFile(out,data,n>65536 ? 65536 : (DWORD)n,&written,NULL) || !written) return false;
        n-=written;
        data+=written;
    }
    return true;
}

static bool replace(const char *path, const char *data, size_t n) {
    wchar_t *file=zc_wide(path);
    if (!file) return false;
    size_t cap=wcslen(file)+32;
    wchar_t *tmp=malloc(cap*sizeof(*tmp));
    bool ok=false;
    for (unsigned i=0; tmp && i<100; ++i) {
        swprintf(tmp,cap,L"%ls.%lu.%u.tmp",file,GetCurrentProcessId(),i);
        HANDLE h=CreateFileW(tmp,GENERIC_WRITE,0,NULL,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,NULL);
        if (h==INVALID_HANDLE_VALUE) {
            if (GetLastError()==ERROR_FILE_EXISTS) continue;
            break;
        }
        ok=write_all(h,data,n) && FlushFileBuffers(h);
        if (!CloseHandle(h)) ok=false;
        if (!ok || !MoveFileExW(tmp,file,MOVEFILE_REPLACE_EXISTING|MOVEFILE_WRITE_THROUGH)) {
            DeleteFileW(tmp);
            ok=false;
        }
        break;
    }
    free(file);
    free(tmp);
    return ok;
}

static bool expired(HANDLE h, const FILETIME *modified) {
    FILETIME current;
    GetSystemTimeAsFileTime(&current);
    ULARGE_INTEGER now={.LowPart=current.dwLowDateTime,.HighPart=current.dwHighDateTime};
    ULARGE_INTEGER then={.LowPart=modified->dwLowDateTime,.HighPart=modified->dwHighDateTime};
    if (now.QuadPart>then.QuadPart && now.QuadPart-then.QuadPart>UINT64_C(36000000000)) return true;
    char text[64]={0};
    DWORD n;
    if (!ReadFile(h,text,sizeof(text)-1,&n,NULL)) return false;
    DWORD pid=strtoul(text,NULL,10);
    if (!pid || pid==GetCurrentProcessId()) return false;
    HANDLE process=OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION,FALSE,pid);
    if (!process) return GetLastError()==ERROR_INVALID_PARAMETER;
    DWORD code;
    bool dead=GetExitCodeProcess(process,&code) && code!=STILL_ACTIVE;
    CloseHandle(process);
    return dead;
}

// 以 handle 刪除自己建立的同一個鎖檔，不能誤刪另一個程序後來取得的鎖。
static void release(const wchar_t *path, const BY_HANDLE_FILE_INFORMATION *owner) {
    HANDLE h=CreateFileW(path,GENERIC_READ|DELETE,0,NULL,OPEN_EXISTING,FILE_FLAG_OPEN_REPARSE_POINT,NULL);
    if (h==INVALID_HANDLE_VALUE) return;
    BY_HANDLE_FILE_INFORMATION st;
    if (GetFileInformationByHandle(h,&st) && !(st.dwFileAttributes&FILE_ATTRIBUTE_REPARSE_POINT) &&
        (owner ? (st.dwVolumeSerialNumber==owner->dwVolumeSerialNumber &&
                  st.nFileIndexHigh==owner->nFileIndexHigh && st.nFileIndexLow==owner->nFileIndexLow) :
                 expired(h,&st.ftLastWriteTime))) {
        FILE_DISPOSITION_INFO remove={TRUE};
        SetFileInformationByHandle(h,FileDispositionInfo,&remove,sizeof(remove));
    }
    CloseHandle(h);
}

static bool migrate(const char *user, const wchar_t *marker) {
    if (GetFileAttributesW(marker)!=INVALID_FILE_ATTRIBUTES) return true;
    if (!zc_settings_adopt_both(user,replace)) return false;
    HANDLE h=CreateFileW(marker,GENERIC_WRITE,0,NULL,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,NULL);
    if (h==INVALID_HANDLE_VALUE) return GetLastError()==ERROR_FILE_EXISTS;
    bool ok=write_all(h,"206\n",4);
    if (!CloseHandle(h)) ok=false;
    if (!ok) DeleteFileW(marker);
    return ok;
}

static bool change(const wchar_t *lock, const char *user, bool enabled, const wchar_t *marker) {
    ULONGLONG start=GetTickCount64();
    do {
        HANDLE h=CreateFileW(lock,GENERIC_WRITE|FILE_READ_ATTRIBUTES,FILE_SHARE_READ|FILE_SHARE_WRITE,
                             NULL,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,NULL);
        if (h!=INVALID_HANDLE_VALUE) {
            BY_HANDLE_FILE_INFORMATION id;
            bool known=GetFileInformationByHandle(h,&id)!=0;
            char text[32];
            int n=snprintf(text,sizeof(text),"%lu\n",GetCurrentProcessId());
            bool ok=known && n>0 && n<(int)sizeof(text) && write_all(h,text,(size_t)n);
            if (!CloseHandle(h)) ok=false;
            if (ok) ok=marker ? migrate(user,marker) : zc_settings_change(user,enabled,replace);
            if (known) release(lock,&id);
            return ok;
        }
        DWORD err=GetLastError();
        if (err!=ERROR_FILE_EXISTS && err!=ERROR_ALREADY_EXISTS && err!=ERROR_SHARING_VIOLATION) return false;
        release(lock,NULL);
        Sleep(10);
    } while (GetTickCount64()-start<2000);
    return false;
}

static wchar_t *update_file(const char *user, const wchar_t *suffix) {
    wchar_t *file=zc_wide(user);
    if (!file) return NULL;
    size_t n=wcslen(file);
    while (n && file[n-1]!=L'\\' && file[n-1]!=L'/') --n;
    size_t bytes=(wcslen(suffix)+1)*sizeof(*file);
    wchar_t *path=malloc(n*sizeof(*file)+bytes);
    if (path) {
        memcpy(path,file,n*sizeof(*file));
        memcpy(path+n,suffix,bytes);
    }
    free(file);
    return path;
}

static bool write_settings(const char *user, bool enabled, const wchar_t *marker) {
    wchar_t *lock=update_file(user,L"update\\settings-write.lock");
    bool ok=lock && parents(lock) && change(lock,user,enabled,marker);
    free(lock);
    return ok;
}

bool zc_save_simplified(const char *user, bool enabled) {
    return write_settings(user,enabled,NULL);
}

void zc_adopt_both_shift(const char *user) {
    wchar_t *marker=update_file(user,L"update\\toggle-key-both");
    if (!marker || (GetFileAttributesW(marker)==INVALID_FILE_ATTRIBUTES && !write_settings(user,false,marker)))
        fputs(ZC_PRODUCT_ID "-server: 中英切換鍵未換成左右 Shift，下次啟動再試\n",stderr);
    free(marker);
}
