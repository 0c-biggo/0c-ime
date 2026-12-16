#ifndef ZC_ENGINE_REDIRECT_H
#define ZC_ENGINE_REDIRECT_H
// 只在預設啟動時轉交到 engine.json 所指的引擎及配對字典。
void zc_redirect_engine(const char *home, const char *self, int argc, char **argv);
#endif
