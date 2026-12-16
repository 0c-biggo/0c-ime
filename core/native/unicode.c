#include "scalar.h"
#include <stddef.h>
#include <string.h>
#include "print_table.h"

bool zc_next_scalar(const char **at, const char *end, uint32_t *value) {
    if (*at >= end) return false;
    const unsigned char *s = (const unsigned char *)*at;
    unsigned n = *s < 0x80 ? 1 : *s < 0xe0 ? 2 : *s < 0xf0 ? 3 : 4;
    if ((*s >= 0x80 && *s < 0xc2) || *s > 0xf4 || (size_t)(end-*at) < n) return false;
    uint32_t r = n == 1 ? *s : *s & (0x7f >> n);
    for (unsigned i=1; i<n; ++i) {
        if ((s[i] & 0xc0) != 0x80) return false;
        r = (r << 6) | (s[i] & 63);
    }
    if ((n==3 && r<0x800) || (n==4 && r<0x10000) ||
        (r>=0xd800 && r<=0xdfff) || r>0x10ffff) return false;
    *at += n;
    *value = r;
    return true;
}

// 固定採用 core/zhuyin/han.go 的 Unicode 15.0 區段。
bool zc_is_han(uint32_t r) {
    return (r>=0x2e80 && r<=0x2e99) || (r>=0x2e9b && r<=0x2ef3) ||
           (r>=0x2f00 && r<=0x2fd5) || r==0x3005 || r==0x3007 ||
           (r>=0x3021 && r<=0x3029) || (r>=0x3038 && r<=0x303b) ||
           (r>=0xf900 && r<=0xfa6d) || (r>=0xfa70 && r<=0xfad9) ||
           (r>=0x16fe2 && r<=0x16fe3) || (r>=0x16ff0 && r<=0x16ff1) ||
           (r>=0x3400 && r<=0x4dbf) || (r>=0x4e00 && r<=0x9fff) ||
           (r>=0x20000 && r<=0x2a6df) || (r>=0x2a700 && r<=0x2b739) ||
           (r>=0x2b740 && r<=0x2b81d) || (r>=0x2b820 && r<=0x2cea1) ||
           (r>=0x2ceb0 && r<=0x2ebe0) || (r>=0x2f800 && r<=0x2fa1d) ||
           (r>=0x30000 && r<=0x3134a) || (r>=0x31350 && r<=0x323af);
}

bool zc_is_space(uint32_t r) {
    return (r>=9 && r<=13) || r==0x20 || r==0x85 || r==0xa0 ||
           r==0x1680 || (r>=0x2000 && r<=0x200a) || r==0x2028 || r==0x2029 ||
           r==0x202f || r==0x205f || r==0x3000;
}

// 只接收單一可列印字元。控制碼、格式字元與多字元的按鍵名稱不當成輸入文字。
bool zc_print_key(const char *key) {
    const char *p=key, *end=key+strlen(key);
    uint32_t r;
    if (!zc_next_scalar(&p,end,&r) || p!=end) return false;
    size_t lo=0, hi=sizeof(print_bounds)/sizeof(*print_bounds);
    while (lo<hi) {
        size_t mid=lo+(hi-lo)/2;
        if (r<print_bounds[mid]) hi=mid;
        else lo=mid+1;
    }
    return lo%2!=0;
}
