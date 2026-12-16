#ifndef ZC_TEST_ENTRY_H
#define ZC_TEST_ENTRY_H
#include <stdlib.h>

static inline unsigned test_threads(void) {
    const char *n=getenv("ZC_TEST_THREADS");
    return n ? (unsigned)atoi(n) : 2;
}

#ifdef _WIN32
#include "win_path.h"
#include <fcntl.h>
#include <io.h>
#include <stdio.h>

// Windows 測試程序同樣以 UTF-8 傳遞路徑與測試文字，管線不轉換 CR/LF。
static int run_driver(int argc, char **argv);

int wmain(int argc, wchar_t **args) {
    if (_setmode(_fileno(stdin),_O_BINARY)<0 || _setmode(_fileno(stdout),_O_BINARY)<0) return 1;
    char **argv=calloc((size_t)argc+1,sizeof(*argv));
    if (!argv) return 1;
    int count=0;
    while (count<argc && (argv[count]=zc_utf8(args[count]))) ++count;
    int rc=count==argc ? run_driver(argc,argv) : 1;
    for (int i=0; i<count; ++i) free(argv[i]);
    free(argv);
    return rc;
}
#else
#define run_driver main
#endif
#endif
