#include "custom.h"
#include <assert.h>
#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static void query(zc_custom *v, char *line) {
    zc_syllable s[ZC_CUSTOM_LENGTH];
    size_t n=0;
    for (char *t=strtok(line," "); t; t=strtok(NULL," ")) {
        assert(n<ZC_CUSTOM_LENGTH && strlen(t)<sizeof(s[n].text));
        strcpy(s[n++].text,t);
    }
    printf("prefix %d\n",zc_custom_has_prefix(v,s,n));
    for (size_t len=n; len<=zc_custom_longest(v); ++len) {
        zc_range r=zc_custom_find(v,s,n,len);
        for (size_t j=r.begin; j<r.end; ++j) {
            zc_entry e;
            const zc_syllable *reading;
            assert(zc_custom_entry(v,j,&e,&reading) && e.length==len && e.index==j && e.prw==1);
            assert(zc_custom_has(v,e));
            char key[sizeof(s)]={0};
            for (size_t k=0; k<len; ++k) {
                if (k) strcat(key," ");
                strcat(key,reading[k].text);
            }
            printf("%s %s %d\n",e.surface,key,zc_custom_has_reading(v,e,key));
        }
    }
}

int main(void) {
    char line[512];
    assert(fgets(line,sizeof(line),stdin));
    size_t size=(size_t)strtoull(line,NULL,10);
    char *buf=malloc(size+1);
    assert(buf && fread(buf,1,size,stdin)==size);
    zc_custom *v=NULL;
    zc_store_status status=zc_custom_load(buf,size,&v);
    free(buf);
    char *data=NULL;
    size_t bytes=0;
    if (status!=ZC_STORE_OK) {
        assert(!v && zc_custom_save(v,&data,&bytes)!=ZC_STORE_OK && !data && !bytes);
        puts(status==ZC_STORE_NEWER ? "newer" : "invalid");
        return 0;
    }
    assert(zc_custom_save(v,&data,&bytes)==ZC_STORE_OK);
    assert(fwrite(data,1,bytes,stdout)==bytes);
    putchar('\n');
    zc_custom_free(v);
    assert(zc_custom_load(data,bytes,&v)==ZC_STORE_OK);
    free(data);
    printf("%" PRIu64 " %zu %zu\n",zc_custom_version(v),zc_custom_count(v),zc_custom_longest(v));
    while (fgets(line,sizeof(line),stdin)) {
        line[strcspn(line,"\n")]=0;
        char *raw=line+1;
        if (*line=='R') query(v,raw);
        else {
            zc_entry e={.surface=raw,.bytes=strlen(raw)};
            printf("%d %d %d",zc_custom_has(v,e),zc_custom_english(v,raw,false),zc_custom_english(v,raw,true));
            const char *out[6];
            size_t n=zc_custom_suggest(v,raw,out,6);
            for (size_t j=0; j<n; ++j) printf(" %s",out[j]);
            putchar('\n');
        }
    }
    zc_custom_free(v);
    return 0;
}
