#include "unseal.h"
#include <stdbool.h>
#include <string.h>

// 對應 internal/datapack/seal.go 的 AES-256-CTR。雜湊在解封後由載入端檢查。
static const uint8_t key[32]={
    0x6c,0x69,0x6e,0x67,0x78,0x69,0x2d,0x7a,0x68,0x75,0x79,0x69,0x6e,0x2d,0x30,0x63,
    0x9e,0x31,0x5a,0xc7,0x04,0xd2,0x88,0x1f,0x6b,0xe5,0x40,0x93,0x27,0xbc,0x5d,0x0a
};

#if defined(_WIN32) || defined(__APPLE__)
#ifdef _WIN32
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <bcrypt.h>
#else
#include <CommonCrypto/CommonCryptor.h>
#endif

// 系統 AES 一次處理一批計數器。與 Go cipher.NewCTR 相同，以大端序對整個 128 位元進位。
static bool apply(uint8_t *p, size_t n, const uint8_t *iv) {
    bool ok=false;
#ifdef _WIN32
    BCRYPT_ALG_HANDLE alg=NULL;
    BCRYPT_KEY_HANDLE cipher=NULL;
    if (BCryptOpenAlgorithmProvider(&alg,BCRYPT_AES_ALGORITHM,NULL,0)<0 ||
        BCryptSetProperty(alg,BCRYPT_CHAINING_MODE,(PUCHAR)BCRYPT_CHAIN_MODE_ECB,sizeof(BCRYPT_CHAIN_MODE_ECB),0)<0 ||
        BCryptGenerateSymmetricKey(alg,&cipher,NULL,0,(PUCHAR)key,sizeof(key),0)<0) goto done;
#else
    CCCryptorRef cipher=NULL;
    if (CCCryptorCreate(kCCEncrypt,kCCAlgorithmAES,kCCOptionECBMode,key,sizeof(key),NULL,&cipher)!=kCCSuccess)
        return false;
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
#else
        size_t used;
        if (CCCryptorUpdate(cipher,blocks,rounded,blocks,sizeof(blocks),&used)!=kCCSuccess || used!=rounded)
            goto done;
#endif
        for (size_t i=0; i<count; ++i) p[i]^=blocks[i];
        p+=count;
        n-=count;
    }
    ok=true;
done:
#ifdef _WIN32
    if (cipher) BCryptDestroyKey(cipher);
    if (alg) BCryptCloseAlgorithmProvider(alg,0);
#else
    CCCryptorRelease(cipher);
#endif
    return ok;
}
#else
#include <openssl/evp.h>

static bool apply(uint8_t *p, size_t n, const uint8_t *iv) {
    EVP_CIPHER_CTX *cipher=EVP_CIPHER_CTX_new();
    if (!cipher) return false;
    bool ok=EVP_EncryptInit_ex(cipher,EVP_aes_256_ctr(),NULL,key,iv)==1;
    int used;
    while (ok && n) {
        int count=n>1048576 ? 1048576 : (int)n;
        ok=EVP_EncryptUpdate(cipher,p,&used,p,count)==1 && used==count;
        p+=count;
        n-=count;
    }
    uint8_t tail[EVP_MAX_BLOCK_LENGTH];
    ok=ok && EVP_EncryptFinal_ex(cipher,tail,&used)==1 && used==0;
    EVP_CIPHER_CTX_free(cipher);
    return ok;
}
#endif

const uint8_t *zc_unseal(uint8_t *data, size_t *size) {
    static const uint8_t magic[]={'0','c','D','A','T','A',0,1};
    if (!data || !size) return NULL;
    if (*size<sizeof(magic) || memcmp(data,magic,sizeof(magic))) return data;
    size_t header=sizeof(magic)+16;
    if (*size<header || !apply(data+header,*size-header,data+sizeof(magic))) return NULL;
    *size-=header;
    return data+header;
}
