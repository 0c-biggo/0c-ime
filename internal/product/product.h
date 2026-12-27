// 產品身分的 C／C++ 版，與 zhuyin.go、zigen.go 同一張表（product_test.go 逐項核對）。
// 預設是靈犀注音；以 -DZC_PRODUCT_ZIGEN 建置是靈犀字根（make PRODUCT=zigen）。
#ifndef ZC_PRODUCT_H
#define ZC_PRODUCT_H

#ifdef ZC_PRODUCT_ZIGEN
#define ZC_PRODUCT_ID "0c-zigen"
#define ZC_PRODUCT_NAME "靈犀字根"
#define ZC_PRODUCT_SETTINGS "靈犀字根設定"
#define ZC_PRODUCT_BUS "org.biggo.zigen"
#define ZC_PRODUCT_LINUX_DATA ".local/share/0c-zigen"
#define ZC_PRODUCT_LINUX_RUNTIME "0c-zigen/0c-zigen.sock"
#define ZC_PRODUCT_LINUX_STATE "0c-zigen"
#define ZC_PRODUCT_ENGLISH_ICON "0c-zigen-english"
#define ZC_PRODUCT_TABLE_KINDS " lingmi table "
#define ZC_PRODUCT_NO_DAYI "沒有可用的碼表，請到「靈犀字根設定」下載"
#define ZC_PRODUCT_NO_TABLE "沒有可用的碼表，請到「靈犀字根設定」匯入"
#define ZC_PRODUCT_WINDOWS_DATA "0c-Zigen"
#define ZC_PRODUCT_WINDOWS_PIPE "\\\\.\\pipe\\0c-zigen"
#else
#define ZC_PRODUCT_ID "0c"
#define ZC_PRODUCT_NAME "靈犀注音"
#define ZC_PRODUCT_SETTINGS "靈犀注音設定"
#define ZC_PRODUCT_BUS "org.biggo.ime"
#define ZC_PRODUCT_LINUX_DATA ".local/share/zuin"
#define ZC_PRODUCT_LINUX_RUNTIME "0c/0c.sock"
#define ZC_PRODUCT_LINUX_STATE "zuin"
#define ZC_PRODUCT_ENGLISH_ICON "0c-english"
#define ZC_PRODUCT_WINDOWS_DATA "Zuin"
#define ZC_PRODUCT_WINDOWS_PIPE "\\\\.\\pipe\\0c"
#endif

#endif
