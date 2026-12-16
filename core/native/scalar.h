#ifndef ZC_SCALAR_H
#define ZC_SCALAR_H

#include <stdbool.h>
#include <stdint.h>

bool zc_next_scalar(const char **at, const char *end, uint32_t *value);
bool zc_is_han(uint32_t r);
bool zc_print_key(const char *key);
bool zc_is_space(uint32_t r);
#endif
