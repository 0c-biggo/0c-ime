#ifndef ZC_CHILD_WINDOWS_H
#define ZC_CHILD_WINDOWS_H
#include "win_path.h"
#include <stdbool.h>

// 只繼承標準輸入、輸出和 NUL。成功時呼叫端持有子程序與兩個可非同步讀寫的管道。
bool zc_spawn_stdio(const wchar_t *exe, wchar_t *cmd, HANDLE *process, HANDLE *reader, HANDLE *writer, bool *missing);
#endif
