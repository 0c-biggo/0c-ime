#include "remind.h"
#include <assert.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>

int main(int argc, char **argv) {
    const uint64_t hour=UINT64_C(3600000000000);
    zc_reminder r={.last=123};
    assert(!zc_remind_due(&r,123+hour,true));
    r.committed=true;
    assert(!zc_remind_due(&r,122+hour,true));
    assert(!zc_remind_due(&r,123+hour,false));
    assert(zc_remind_due(&r,123+hour,true));
    assert(!zc_remind_due(&r,123+2*hour,true));
    if (argc==1) return 0;
    if (argc==4) {
        puts(zc_remind_check(argv[1],argv[2],strtoll(argv[3],NULL,10)) ? "yes" : "no");
        return 0;
    }
    assert(argc==3);
    zc_remind_launch(argv[1],argv[2],true);
    pthread_exit(NULL);
}
