#include "unseal.h"
#include <stdbool.h>
#include <string.h>

// 對應 internal/datapack/seal.go 的 AES-256-CTR。雜湊在解封後由載入端檢查。
static const uint8_t key[32]={
    0x6c,0x69,0x6e,0x67,0x78,0x69,0x2d,0x7a,0x68,0x75,0x79,0x69,0x6e,0x2d,0x30,0x63,
    0x9e,0x31,0x5a,0xc7,0x04,0xd2,0x88,0x1f,0x6b,0xe5,0x40,0x93,0x27,0xbc,0x5d,0x0a
};

#ifdef _WIN32
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <bcrypt.h>
#elif defined(__APPLE__)
#include <CommonCrypto/CommonCryptor.h>
#else
// Linux 自帶 AES-256 的加密方向（FIPS 197），不連結 libcrypto：它的 soname 隨發行版而定，缺了引擎就起不來（#455）。
// 只用來解開舊版資料包，金鑰隨程式出貨，不需要抵抗時序側通道。
static const uint8_t sbox[256]={
    0x63,0x7c,0x77,0x7b,0xf2,0x6b,0x6f,0xc5,0x30,0x01,0x67,0x2b,0xfe,0xd7,0xab,0x76,
    0xca,0x82,0xc9,0x7d,0xfa,0x59,0x47,0xf0,0xad,0xd4,0xa2,0xaf,0x9c,0xa4,0x72,0xc0,
    0xb7,0xfd,0x93,0x26,0x36,0x3f,0xf7,0xcc,0x34,0xa5,0xe5,0xf1,0x71,0xd8,0x31,0x15,
    0x04,0xc7,0x23,0xc3,0x18,0x96,0x05,0x9a,0x07,0x12,0x80,0xe2,0xeb,0x27,0xb2,0x75,
    0x09,0x83,0x2c,0x1a,0x1b,0x6e,0x5a,0xa0,0x52,0x3b,0xd6,0xb3,0x29,0xe3,0x2f,0x84,
    0x53,0xd1,0x00,0xed,0x20,0xfc,0xb1,0x5b,0x6a,0xcb,0xbe,0x39,0x4a,0x4c,0x58,0xcf,
    0xd0,0xef,0xaa,0xfb,0x43,0x4d,0x33,0x85,0x45,0xf9,0x02,0x7f,0x50,0x3c,0x9f,0xa8,
    0x51,0xa3,0x40,0x8f,0x92,0x9d,0x38,0xf5,0xbc,0xb6,0xda,0x21,0x10,0xff,0xf3,0xd2,
    0xcd,0x0c,0x13,0xec,0x5f,0x97,0x44,0x17,0xc4,0xa7,0x7e,0x3d,0x64,0x5d,0x19,0x73,
    0x60,0x81,0x4f,0xdc,0x22,0x2a,0x90,0x88,0x46,0xee,0xb8,0x14,0xde,0x5e,0x0b,0xdb,
    0xe0,0x32,0x3a,0x0a,0x49,0x06,0x24,0x5c,0xc2,0xd3,0xac,0x62,0x91,0x95,0xe4,0x79,
    0xe7,0xc8,0x37,0x6d,0x8d,0xd5,0x4e,0xa9,0x6c,0x56,0xf4,0xea,0x65,0x7a,0xae,0x08,
    0xba,0x78,0x25,0x2e,0x1c,0xa6,0xb4,0xc6,0xe8,0xdd,0x74,0x1f,0x4b,0xbd,0x8b,0x8a,
    0x70,0x3e,0xb5,0x66,0x48,0x03,0xf6,0x0e,0x61,0x35,0x57,0xb9,0x86,0xc1,0x1d,0x9e,
    0xe1,0xf8,0x98,0x11,0x69,0xd9,0x8e,0x94,0x9b,0x1e,0x87,0xe9,0xce,0x55,0x28,0xdf,
    0x8c,0xa1,0x89,0x0d,0xbf,0xe6,0x42,0x68,0x41,0x99,0x2d,0x0f,0xb0,0x54,0xbb,0x16
};

typedef struct {
    uint32_t round[60], table[256];
} aes;

static uint32_t ror(uint32_t v, int bits) { return v>>bits | v<<(32-bits); }
static uint32_t load(const uint8_t *p) {
    return (uint32_t)p[0]<<24 | (uint32_t)p[1]<<16 | (uint32_t)p[2]<<8 | p[3];
}
// 取 a、b、c、d 各一個位元組過 S-box 組成一個字，同時完成 SubBytes 與 ShiftRows。
static uint32_t sub(uint32_t a, uint32_t b, uint32_t c, uint32_t d) {
    return (uint32_t)sbox[a>>24]<<24 | (uint32_t)sbox[b>>16&255]<<16 |
        (uint32_t)sbox[c>>8&255]<<8 | sbox[d&255];
}

static void aes_init(aes *a) {
    uint32_t rcon=1;
    for (int i=0; i<60; ++i) {
        if (i<8) { a->round[i]=load(key+4*i); continue; }
        uint32_t v=a->round[i-1];
        if (i%8==0) {
            v=ror(v,24);
            v=sub(v,v,v,v)^rcon<<24;
            rcon<<=1;
        } else if (i%8==4) v=sub(v,v,v,v);
        a->round[i]=a->round[i-8]^v;
    }
    for (int i=0; i<256; ++i) {
        uint32_t s=sbox[i], twice=(s<<1^(s>>7)*0x11b)&255;
        a->table[i]=twice<<24 | s<<16 | s<<8 | (twice^s);
    }
}

static uint32_t mix(const aes *a, uint32_t w, uint32_t x, uint32_t y, uint32_t z) {
    return a->table[w>>24] ^ ror(a->table[x>>16&255],8) ^ ror(a->table[y>>8&255],16) ^ ror(a->table[z&255],24);
}

static void aes_block(const aes *a, uint8_t *block) {
    const uint32_t *k=a->round;
    uint32_t w=load(block)^k[0], x=load(block+4)^k[1], y=load(block+8)^k[2], z=load(block+12)^k[3];
    for (int i=1; i<14; ++i) {
        k+=4;
        uint32_t p=mix(a,w,x,y,z)^k[0], q=mix(a,x,y,z,w)^k[1], r=mix(a,y,z,w,x)^k[2], s=mix(a,z,w,x,y)^k[3];
        w=p; x=q; y=r; z=s;
    }
    uint32_t out[4]={sub(w,x,y,z)^k[4], sub(x,y,z,w)^k[5], sub(y,z,w,x)^k[6], sub(z,w,x,y)^k[7]};
    for (int i=0; i<16; ++i) block[i]=(uint8_t)(out[i/4]>>(24-8*(i%4)));
}
#endif

// 以區塊加密處理一批計數器（Windows、macOS 用系統 AES）。與 Go cipher.NewCTR 相同，以大端序對整個 128 位元進位。
static bool apply(uint8_t *p, size_t n, const uint8_t *iv) {
    bool ok=false;
#ifdef _WIN32
    BCRYPT_ALG_HANDLE alg=NULL;
    BCRYPT_KEY_HANDLE cipher=NULL;
    if (BCryptOpenAlgorithmProvider(&alg,BCRYPT_AES_ALGORITHM,NULL,0)<0 ||
        BCryptSetProperty(alg,BCRYPT_CHAINING_MODE,(PUCHAR)BCRYPT_CHAIN_MODE_ECB,sizeof(BCRYPT_CHAIN_MODE_ECB),0)<0 ||
        BCryptGenerateSymmetricKey(alg,&cipher,NULL,0,(PUCHAR)key,sizeof(key),0)<0) goto done;
#elif defined(__APPLE__)
    CCCryptorRef cipher=NULL;
    if (CCCryptorCreate(kCCEncrypt,kCCAlgorithmAES,kCCOptionECBMode,key,sizeof(key),NULL,&cipher)!=kCCSuccess)
        return false;
#else
    aes cipher;
    aes_init(&cipher);
#endif
    uint8_t counter[16], blocks[16384];
    memcpy(counter,iv,sizeof(counter));
    while (n) {
        size_t count=n<sizeof(blocks) ? n : sizeof(blocks);
        size_t rounded=(count+15)/16*16;
        for (size_t i=0; i<rounded; i+=16) {
            memcpy(blocks+i,counter,16);
            for (int j=15; j>=0 && !++counter[j]; --j) {}
        }
#ifdef _WIN32
        ULONG used;
        if (BCryptEncrypt(cipher,blocks,(ULONG)rounded,NULL,NULL,0,blocks,sizeof(blocks),&used,0)<0 || used!=rounded)
            goto done;
#elif defined(__APPLE__)
        size_t used;
        if (CCCryptorUpdate(cipher,blocks,rounded,blocks,sizeof(blocks),&used)!=kCCSuccess || used!=rounded)
            goto done;
#else
        for (size_t i=0; i<rounded; i+=16) aes_block(&cipher,blocks+i);
#endif
        for (size_t i=0; i<count; ++i) p[i]^=blocks[i];
        p+=count;
        n-=count;
    }
    ok=true;
#if defined(_WIN32) || defined(__APPLE__)
done:
#endif
#ifdef _WIN32
    if (cipher) BCryptDestroyKey(cipher);
    if (alg) BCryptCloseAlgorithmProvider(alg,0);
#elif defined(__APPLE__)
    CCCryptorRelease(cipher);
#endif
    return ok;
}

const uint8_t *zc_unseal(uint8_t *data, size_t *size) {
    if (!data || !size) return NULL;
    if (!zc_is_sealed(data,*size)) return data;
    size_t header=ZC_SEAL_MAGIC_SIZE+16;
    if (*size<header || !apply(data+header,*size-header,data+ZC_SEAL_MAGIC_SIZE)) return NULL;
    *size-=header;
    return data+header;
}
