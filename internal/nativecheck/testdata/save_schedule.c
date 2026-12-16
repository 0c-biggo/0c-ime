#include "save_schedule.h"
#include <assert.h>
#include <stdio.h>

// 與原 Go 服務逐項比對過的 628 次到期及取走判斷。單調時鐘由零開始。
int main(void) {
    const uint64_t second=1000000000;
    zc_save_schedule s={0};
    assert(!zc_save_due(&s,0,0));
    zc_save_changed(&s,0,false);
    assert(!zc_save_due(&s,10*second-1,0));
    assert(zc_save_due(&s,10*second,0));
    assert(!zc_save_due(&s,10*second,10*second+1));

    // 寫入失敗後仍以最早的變更計算上限，保留寫入期間的新學習。
    zc_save_schedule before=zc_save_take(&s);
    assert(before.dirty);
    zc_save_changed(&s,30*second,false);
    zc_save_restore(&s,before);
    assert(!zc_save_due(&s,60*second-1,59*second));
    assert(zc_save_due(&s,60*second,60*second));
    assert(zc_save_take(&s).dirty);

    // 明確刪除學習須立即存檔，失敗後仍為急件。
    zc_save_changed(&s,61*second,true);
    assert(zc_save_due(&s,61*second,61*second));
    before=zc_save_take(&s);
    assert(before.dirty);
    zc_save_restore(&s,before);
    zc_save_changed(&s,62*second,false);
    assert(zc_save_due(&s,62*second,62*second));
    assert(zc_save_take(&s).dirty);
    assert(!zc_save_take(&s).dirty);

    zc_save_changed(&s,63*second,false);
    assert(zc_save_take(&s).dirty);
    zc_save_changed(&s,64*second,false);
    assert(!zc_save_due(&s,74*second-1,63*second));
    assert(zc_save_due(&s,74*second,63*second));
    assert(zc_save_take(&s).dirty);

    // 持續打字，每三秒產生一次新學習。首次到期後三秒才有下一筆變更。
    for (unsigned i=0; i<=600; ++i) {
        uint64_t now=(i+100)*second;
        if (i%3==0) zc_save_changed(&s,now,false);
        bool due=i%63==60;
        assert(zc_save_due(&s,now,now)==due);
        if (due) assert(zc_save_take(&s).dirty);
    }
    assert(zc_save_take(&s).dirty); // 交接時尚未到期也要取走
    puts("PASS save schedule");
    return 0;
}
