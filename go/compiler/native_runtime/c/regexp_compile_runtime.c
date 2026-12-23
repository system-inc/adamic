#include "adamic.h"
#include "regexp_compile_v8.h"
#ifdef ADAMIC_REGEXP_RUNTIME_COMPILER
#include <string.h>
#include "regexp_compile_wildcard.h"
/* Each arena block is owned by a zero-length raw array, whose normal destructor
 * frees its buffer. A reference array owns all blocks; no cache or GC is used. */
static void regex_runtime_take(void *owner,void *block) {
    adamic_array *raw=adamic_array_make(0,0);raw->elements=block;
    adamic_array_push(owner,(adamic_value){.reference=raw});
}
static adamic_string *regex_runtime_source(adamic_string *pattern,unsigned flags) {
    if(pattern->length==0){adamic_string *empty=adamic_string_allocate(4);memcpy((char *)empty->bytes,"(?:)",4);return empty;}
    adamic_string *source=adamic_string_allocate(pattern->length*6);
    char *out=(char *)source->bytes;size_t count=0,depth=0;bool escaped=false;
    for(size_t i=0;i<pattern->length;i++){
        unsigned char byte=(unsigned char)pattern->bytes[i];const char *escape=NULL;
        if(byte=='\n')escape="n";else if(byte=='\r')escape="r";
        else if(byte==0xe2&&i+2<pattern->length&&(unsigned char)pattern->bytes[i+1]==0x80){if((unsigned char)pattern->bytes[i+2]==0xa8)escape="u2028";else if((unsigned char)pattern->bytes[i+2]==0xa9)escape="u2029";
            if(escape!=NULL)i+=2;}
        if(escape!=NULL){if(!escaped)out[count++]='\\';
            size_t n=strlen(escape);memcpy(out+count,escape,n);count+=n;escaped=false;continue;}
        if(!escaped){if(byte=='['&&((flags&REGEX_FLAG_V)||depth==0))depth++;
            if(byte==']'&&depth>0)depth--;}
        if(byte=='/'&&!escaped&&depth==0)out[count++]='\\';
        out[count++]=(char)byte;escaped=byte=='\\'?!escaped:false;
    }
    source->length=count;return source;
}
adamic_object *adamic_regex_compile_new(adamic_string *pattern,adamic_string *flags) {
    if(pattern==NULL)pattern=&adamic_string_empty;
    if(flags==NULL)flags=&adamic_string_empty;
    adamic_regex_parse_result result;adamic_regex_parse_native((const unsigned char *)pattern->bytes,pattern->length,(const unsigned char *)flags->bytes,flags->length,&result);
    adamic_regex_program *program=result.status==0?adamic_regex_compile_checked(&result):NULL;
    if(program==NULL){
        const char *message=result.message;if(message==NULL)message=result.reference_reason;
        if(message==NULL)message="RegExp runtime compiler: out of memory";
        size_t length=result.message!=NULL?result.message_length:strlen(message);
        /* Only status 1 is Node's SyntaxError. Resource failures, missing
         * native features and V8 divergences must escape tsc's catch path. */
        if(result.status!=1){
            const char prefix[]="RegExp runtime compilation refused for /";
            size_t fixed=sizeof(prefix)-1+3;
            if(pattern->length>SIZE_MAX-fixed || flags->length>SIZE_MAX-fixed-pattern->length || length>SIZE_MAX-fixed-pattern->length-flags->length)
                adamic_panic("RegExp runtime compiler: diagnostic too large",sizeof("RegExp runtime compiler: diagnostic too large")-1);
            adamic_string *diagnostic=adamic_string_allocate(fixed+pattern->length+flags->length+length);
            char *out=(char *)diagnostic->bytes;size_t at=0;
            memcpy(out,prefix,sizeof(prefix)-1);at+=sizeof(prefix)-1;
            memcpy(out+at,pattern->bytes,pattern->length);at+=pattern->length;out[at++]='/';
            memcpy(out+at,flags->bytes,flags->length);at+=flags->length;out[at++]=':';out[at++]=' ';
            memcpy(out+at,message,length);
            adamic_regex_parse_free(&result);adamic_panic(diagnostic->bytes,diagnostic->length);
        }
        adamic_string *text=adamic_string_allocate(length);memcpy((char *)text->bytes,message,length);
        adamic_object *error=adamic_error_new(text);adamic_release(text);
        adamic_string *name=adamic_string_allocate(11);memcpy((char *)name->bytes,"SyntaxError",11);adamic_release(error->slots[0].reference);error->slots[0].reference=name;
        adamic_regex_parse_free(&result);adamic_thrown=error;return NULL;
    }
    if(program->group_count!=0){
        size_t n=program->group_count;adamic_shape *shape=adamic_regex_parse_allocate(&result,sizeof(*shape));
        const char **names=adamic_regex_parse_allocate(&result,(n+1)*sizeof(*names));bool *references=adamic_regex_parse_allocate(&result,(n+1)*(sizeof(*references)+sizeof(adamic_field_kind)));
        if(shape==NULL||names==NULL||references==NULL)adamic_panic("out of memory",13);
        adamic_field_kind *kinds=(adamic_field_kind *)(references+n+1);
        for(size_t i=0;i<n;i++){kinds[i]=adamic_field_reference;names[i]=program->group_shape->names[i];references[i]=true;}names[n]="#compiler";references[n]=true;kinds[n]=adamic_field_reference;
        *shape=(adamic_shape){n+1,names,references,&adamic_groups_methods,kinds};adamic_shape_check(shape);program->group_shape=shape;
    }
    adamic_string *source=regex_runtime_source(pattern,program->flags);
    char ordered[8];size_t count=0;const char *letters="dgimsuvy";const unsigned bits[]={32,8,1,2,128,4,64,16};
    for(size_t i=0;i<8;i++)if((program->flags&bits[i])&&(letters[i]!='u'||!(program->flags&REGEX_FLAG_V)))ordered[count++]=letters[i];
    adamic_string *flag_string=adamic_string_allocate(count);memcpy((char *)flag_string->bytes,ordered,count);
    adamic_array *storage=adamic_array_make(0,adamic_ir_Union);adamic_regex_parse_take_memory(&result,regex_runtime_take,storage);
    adamic_object *regex=adamic_regex_new_owned(program,source,flag_string,storage);
    adamic_release(storage);adamic_release(source);adamic_release(flag_string);return regex;
}
adamic_object *adamic_regex_wildcard_new(adamic_string *pattern, adamic_string *flags) {
    static const char message[] = "a regular expression outside the wildcard grammar isn't compiled yet";
    wildcard_state state = {(const unsigned char *)pattern->bytes, 0, pattern->length};
    if ((flags->length != 0 && !(flags->length == 1 && flags->bytes[0] == 'i')) || !grammar(&state)) {
        adamic_panic(message, sizeof message - 1);
    }
    return adamic_regex_compile_new(pattern, flags);
}
#endif
