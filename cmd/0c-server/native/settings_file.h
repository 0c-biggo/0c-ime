#ifndef ZC_SETTINGS_FILE_H
#define ZC_SETTINGS_FILE_H
#include <stdbool.h>

bool zc_make_parents(const char *path);
#ifdef _WIN32
void zc_adopt_both_shift(const char *user);
#endif
bool zc_save_simplified(const char *user, bool enabled);
#endif
