// #477 共用於 Fcitx5 外殼及靜態連結的 0c-ibus 呼叫的短命 CLI。兩者都不需要 X11 開發套件。
// 用 XCB 的 XKB LatchLockState（等同 XkbLockModifiers），X 連線失效也不會讓 Xlib 結束宿主。
#ifndef ZC_X11_CAPS_H
#define ZC_X11_CAPS_H

#include <dlfcn.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

static inline bool zc_x11_local(void) {
    const char *session=getenv("XDG_SESSION_TYPE"), *display=getenv("DISPLAY");
    const char *wayland=getenv("WAYLAND_DISPLAY"), *socket=getenv("WAYLAND_SOCKET");
    return session && !strcmp(session,"x11") && display && *display==':' && display[1] &&
        !(wayland && *wayland) && !(socket && *socket);
}

// libxcb-xkb.so.1 的公開 ABI：cookie 只含 sequence，以下列出各個回覆中會讀取的欄位。
typedef struct { unsigned sequence; } zc_xcb_cookie;
typedef struct { uint8_t header[8], present; } zc_xcb_extension;
typedef struct { uint8_t response, supported; } zc_xkb_use;
typedef struct { uint8_t header[8], mods, base, latched, locked; } zc_xkb_state;

static inline bool zc_x11_caps_state(void *lib,bool clear) {
    void *(*connect_x)(const char *,int *);
    void (*disconnect)(void *);
    int (*error)(void *);
    zc_xcb_cookie (*query)(void *,uint16_t,const char *);
    zc_xcb_extension *(*extension)(void *,zc_xcb_cookie,void **);
    zc_xcb_cookie (*use)(void *,uint16_t,uint16_t);
    zc_xkb_use *(*version)(void *,zc_xcb_cookie,void **);
    zc_xcb_cookie (*get)(void *,uint16_t);
    zc_xkb_state *(*state)(void *,zc_xcb_cookie,void **);
    zc_xcb_cookie (*lock)(void *,uint16_t,uint8_t,uint8_t,uint8_t,uint8_t,uint8_t,uint8_t,uint16_t);
#define ZC_XCB_LOAD(fn,name) do { void *p=dlsym(lib,"xcb_" name); if (!p) return false; memcpy(&fn,&p,sizeof(fn)); } while (0)
    ZC_XCB_LOAD(connect_x,"connect");
    ZC_XCB_LOAD(disconnect,"disconnect");
    ZC_XCB_LOAD(error,"connection_has_error");
    ZC_XCB_LOAD(query,"query_extension");
    ZC_XCB_LOAD(extension,"query_extension_reply");
    ZC_XCB_LOAD(use,"xkb_use_extension");
    ZC_XCB_LOAD(version,"xkb_use_extension_reply");
    ZC_XCB_LOAD(get,"xkb_get_state");
    ZC_XCB_LOAD(state,"xkb_get_state_reply");
    ZC_XCB_LOAD(lock,"xkb_latch_lock_state");
#undef ZC_XCB_LOAD
    void *c=connect_x(NULL,NULL);
    if (!c) return false;
    bool result=false;
    const uint16_t keyboard=0x100; // XkbUseCoreKbd
    const uint8_t caps=2; // LockMask
    if (!error(c)) {
        zc_xcb_extension *wayland=extension(c,query(c,8,"XWAYLAND"),NULL);
        zc_xkb_use *xkb=version(c,use(c,1,0),NULL);
        if (wayland && !wayland->present && xkb && xkb->supported) {
            zc_xkb_state *before=state(c,get(c,keyboard),NULL);
            // 使用者仍按著鎖定鍵時不動，也不碰 Num Lock、群組或其他修飾鍵。
            if (before && (before->locked & caps) && !((before->base | before->latched) & caps)) {
                result=true;
                if (clear) {
                    lock(c,keyboard,caps,0,0,0,0,0,0);
                    zc_xkb_state *after=state(c,get(c,keyboard),NULL);
                    result=after && !((after->locked | after->mods) & caps);
                    free(after);
                }
            }
            free(before);
        }
        free(xkb);
        free(wayland);
    }
    disconnect(c);
    return result;
}

static inline bool zc_x11_caps(bool clear) {
    if (!zc_x11_local()) return false;
    void *lib=dlopen("libxcb-xkb.so.1",RTLD_NOW|RTLD_LOCAL);
    if (!lib) return false;
    bool result=zc_x11_caps_state(lib,clear);
    dlclose(lib);
    return result;
}

static inline bool zc_x11_caps_off(void) { return zc_x11_caps(true); }

#endif
