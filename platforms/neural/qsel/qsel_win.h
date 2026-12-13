/* Windows（MSVC）：qsel.c 用到的 pthreads 與 mmap 以 Win32 實作，名稱照 POSIX，qsel.c 本身不用分兩套。
 * 只涵蓋 qsel.c 用到的部分：互斥鎖（SRWLOCK）、條件變數、建立與等待執行緒、唯讀檔案映射。
 * 路徑是 UTF-8（worker.c 由 wmain 轉來），開檔時轉成 UTF-16，使用者目錄有中文也開得了。 */
#ifndef QSEL_WIN_H
#define QSEL_WIN_H
#ifdef _WIN32

#define WIN32_LEAN_AND_MEAN
#define NOMINMAX
#include <windows.h>
#include <errno.h>
#include <stdlib.h>

typedef SRWLOCK pthread_mutex_t;
typedef CONDITION_VARIABLE pthread_cond_t;
typedef HANDLE pthread_t;
typedef struct {
    size_t stack;
} pthread_attr_t;

static int pthread_mutex_init(pthread_mutex_t *m, const void *a) {
    (void)a;
    InitializeSRWLock(m);
    return 0;
}
static int pthread_mutex_destroy(pthread_mutex_t *m) {
    (void)m;
    return 0;
}
static int pthread_mutex_lock(pthread_mutex_t *m) {
    AcquireSRWLockExclusive(m);
    return 0;
}
static int pthread_mutex_unlock(pthread_mutex_t *m) {
    ReleaseSRWLockExclusive(m);
    return 0;
}
static int pthread_cond_init(pthread_cond_t *c, const void *a) {
    (void)a;
    InitializeConditionVariable(c);
    return 0;
}
static int pthread_cond_destroy(pthread_cond_t *c) {
    (void)c;
    return 0;
}
static int pthread_cond_wait(pthread_cond_t *c, pthread_mutex_t *m) {
    return SleepConditionVariableSRW(c, m, INFINITE, 0) ? 0 : EINVAL;
}
static int pthread_cond_signal(pthread_cond_t *c) {
    WakeConditionVariable(c);
    return 0;
}
static int pthread_cond_broadcast(pthread_cond_t *c) {
    WakeAllConditionVariable(c);
    return 0;
}
static int pthread_attr_init(pthread_attr_t *a) {
    a->stack = 0;
    return 0;
}
static int pthread_attr_destroy(pthread_attr_t *a) {
    (void)a;
    return 0;
}
static int pthread_attr_setstacksize(pthread_attr_t *a, size_t n) {
    a->stack = n;
    return 0;
}

typedef struct {
    void *(*fn)(void *);
    void *arg;
} qsel_thread_start;

static DWORD WINAPI qsel_thread_main(LPVOID p) {
    qsel_thread_start s = *(qsel_thread_start *)p;
    free(p);
    s.fn(s.arg);
    return 0;
}

static int pthread_create(pthread_t *t, const pthread_attr_t *a, void *(*fn)(void *), void *arg) {
    qsel_thread_start *s = malloc(sizeof *s);
    if (!s) return ENOMEM;
    s->fn = fn, s->arg = arg;
    *t = CreateThread(NULL, a ? a->stack : 0, qsel_thread_main, s, a && a->stack ? STACK_SIZE_PARAM_IS_A_RESERVATION : 0, NULL);
    if (!*t) {
        free(s);
        return EAGAIN;
    }
    return 0;
}

static int pthread_join(pthread_t t, void **ret) {
    (void)ret;
    WaitForSingleObject(t, INFINITE);
    CloseHandle(t);
    return 0;
}

/* 唯讀映射整個檔案；失敗回 NULL。 */
static void *qsel_map_readonly(const char *path, size_t *len) {
    int n = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, NULL, 0);
    if (n <= 0) return NULL;
    wchar_t *w = malloc((size_t)n * sizeof *w);
    if (!w) return NULL;
    MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, w, n);
    HANDLE f = CreateFileW(w, GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_DELETE, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    free(w);
    if (f == INVALID_HANDLE_VALUE) return NULL;
    LARGE_INTEGER size;
    void *p = NULL;
    if (GetFileSizeEx(f, &size) && size.QuadPart > 0 && (unsigned long long)size.QuadPart <= SIZE_MAX) {
        HANDLE map = CreateFileMappingW(f, NULL, PAGE_READONLY, 0, 0, NULL);
        if (map) {
            p = MapViewOfFile(map, FILE_MAP_READ, 0, 0, 0);
            CloseHandle(map); /* the view keeps the mapping alive */
        }
        *len = (size_t)size.QuadPart;
    }
    CloseHandle(f);
    return p;
}

static int qsel_unmap(void *p, size_t len) {
    (void)len;
    return UnmapViewOfFile(p) ? 0 : -1;
}

#endif
#endif
