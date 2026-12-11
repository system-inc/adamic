#include "regexp_compile_v8.h"
#ifdef ADAMIC_REGEXP_RUNTIME_COMPILER
#include <string.h>

typedef adamic_regex_parse_node regex_node;
typedef adamic_regex_parse_result regex_context;
typedef adamic_regex_compile_set regex_set;
typedef struct {regex_context *result;unsigned root_flags,parser_flags;bool later_alternative;} regex_v8;
static bool regex_v8_refuse(regex_context *r,const char *behavior,const char *section) {
    if(r->status!=0)return false;
    const char *prefix="RegExp refused: V8 ",*middle=" departs from ECMA-262 ",*suffix="; native and JavaScript must agree";
    size_t length=strlen(prefix)+strlen(behavior)+strlen(middle)+strlen(section)+strlen(suffix);
    char *message=adamic_regex_parse_allocate(r,length+1);if(message==NULL)return false;
    size_t position=0;const char *parts[]={prefix,behavior,middle,section,suffix};
    for(size_t i=0;i<sizeof(parts)/sizeof(parts[0]);i++){size_t count=strlen(parts[i]);memcpy(message+position,parts[i],count);position+=count;}
    message[position]=0;r->status=3;r->reference_reason=behavior;r->message=message;r->message_length=position;return false;
}
static bool regex_v8_modifiers(regex_context *r) {
    return regex_v8_refuse(r,"leaks or drops a scoped i modifier in a later Unicode class or word escape","22.2.2.7 CompileAtom and 22.2.2.7.4 UpdateModifiers");
}
static unsigned regex_v8_modified(unsigned flags,const regex_node *node) {return (flags|node->enable)&~(node->disable&(REGEX_FLAG_I|REGEX_FLAG_M|REGEX_FLAG_S));}
/* Whether a word escape sits in the class, through unions and negations. */
static bool regex_v8_word(regex_context *r,const regex_node *node,bool uppercase_only) {
    adamic_regex_walk walk;adamic_regex_walk_start(&walk,r,node,false);
    bool found=false,exiting=false;
    for(const regex_node *at;(at=adamic_regex_walk_next(&walk,&exiting))!=NULL;) {
        if(at->type==REGEX_PARSE_CLASS_CHARACTER) {
            const regex_node *character=at->left;
            if(character->kind==2 && character->start+1<r->length) {
                unsigned char byte=r->source[character->start+1];
                if(byte=='W'||(!uppercase_only && byte=='w')){found=true;break;}
            }
        }
        if(at->type!=REGEX_PARSE_UNION && at->type!=REGEX_PARSE_NEGATION)adamic_regex_walk_close(adamic_regex_walk_frame_at(&walk,0));
    }
    adamic_regex_walk_free(&walk);
    return found;
}
/* The class as V8 compiles it. The operators evaluate over a heap stack, as
 * adamic_regex_compile_class's do: a union folds each operand in as that
 * operand exits, and the other operators pop theirs on their own exit. A set
 * computed under a failed status is never read, so the walk stops there. */
static regex_set regex_v8_class(regex_context *r,const regex_node *node,unsigned flags) {
    regex_set out={0};if(r->status!=0)return out;
    adamic_regex_walk walk;adamic_regex_walk_start(&walk,r,node,true);
    adamic_regex_stack values;adamic_regex_stack_start(&values,r,sizeof(regex_set));
    bool exiting=false;
    for(const regex_node *at;r->status==0 && (at=adamic_regex_walk_next(&walk,&exiting))!=NULL;) {
        bool combines=at->type==REGEX_PARSE_UNION || at->type==REGEX_PARSE_INTERSECTION || at->type==REGEX_PARSE_SUBTRACTION || at->type==REGEX_PARSE_NEGATION;
        if(!exiting) {
            if(!combines)adamic_regex_walk_close(adamic_regex_walk_frame_at(&walk,0));
            else if(at->type==REGEX_PARSE_UNION && adamic_regex_stack_push(&values)==NULL)break;
            continue;
        }
        regex_set set;
        if(at->type==REGEX_PARSE_UNION)set=adamic_regex_compile_class_take(&values,at);
        else if(at->type==REGEX_PARSE_NEGATION)set=adamic_regex_compile_negate(r,adamic_regex_compile_class_take(&values,at->left),flags&~REGEX_FLAG_V);
        else if(at->type==REGEX_PARSE_INTERSECTION || at->type==REGEX_PARSE_SUBTRACTION) {
            regex_set b=adamic_regex_compile_class_take(&values,at->right),a=adamic_regex_compile_class_take(&values,at->left);
            set=adamic_regex_compile_combine(r,a,b,at->type==REGEX_PARSE_INTERSECTION);
        } else if(at->type==REGEX_PARSE_CLASS_STRING)set=adamic_regex_compile_class(r,at,flags);
        else set=adamic_regex_compile_matched(r,adamic_regex_compile_class(r,at,flags),flags);
        adamic_regex_walk_frame *parent=adamic_regex_walk_frame_at(&walk,1);
        if(parent==NULL)out=set;
        else if(parent->node->type==REGEX_PARSE_UNION){regex_set *union_set=adamic_regex_stack_top(&values,0);*union_set=adamic_regex_compile_union(r,*union_set,set);}
        else {regex_set *slot=adamic_regex_stack_push(&values);if(slot==NULL)break;*slot=set;}
    }
    adamic_regex_walk_free(&walk);adamic_regex_stack_free(&values);
    if(r->status!=0)return (regex_set){0};
    return out;
}
/* A u-mode class, whose only operator is a union. */
static regex_set regex_v8_unicode_class(regex_context *r,const regex_node *node,unsigned flags,unsigned parser_flags) {
    regex_set out={0};if(r->status!=0)return out;
    adamic_regex_walk walk;adamic_regex_walk_start(&walk,r,node,true);
    adamic_regex_stack values;adamic_regex_stack_start(&values,r,sizeof(regex_set));
    bool exiting=false;
    for(const regex_node *at;r->status==0 && (at=adamic_regex_walk_next(&walk,&exiting))!=NULL;) {
        if(!exiting) {
            if(at->type!=REGEX_PARSE_UNION)adamic_regex_walk_close(adamic_regex_walk_frame_at(&walk,0));
            else if(adamic_regex_stack_push(&values)==NULL)break;
            continue;
        }
        regex_set set;
        if(at->type==REGEX_PARSE_UNION)set=adamic_regex_compile_class_take(&values,at);
        else if(at->type==REGEX_PARSE_CLASS_CHARACTER) {
            unsigned operand_flags=flags;
            const regex_node *character=at->left;
            if(character->kind==2 && character->start+1<r->length && (r->source[character->start+1]=='w'||r->source[character->start+1]=='W'))operand_flags=parser_flags;
            set=adamic_regex_compile_matched(r,adamic_regex_compile_character(r,character,operand_flags),operand_flags);
        } else set=adamic_regex_compile_matched(r,adamic_regex_compile_class(r,at,flags),flags);
        adamic_regex_walk_frame *parent=adamic_regex_walk_frame_at(&walk,1);
        if(parent==NULL)out=set;
        else{regex_set *union_set=adamic_regex_stack_top(&values,0);*union_set=adamic_regex_compile_union(r,*union_set,set);}
    }
    adamic_regex_walk_free(&walk);adamic_regex_stack_free(&values);
    if(r->status!=0)return (regex_set){0};
    return out;
}
/* A term the walk reaches that is neither a disjunction, a quantifier nor a group. */
static bool regex_v8_term(regex_v8 *v,const regex_node *node,unsigned flags) {
    regex_context *r=v->result;
    switch(node->type) {
    case REGEX_PARSE_CLASS: {
        regex_set expected=adamic_regex_compile_class(r,node->left,flags);if(r->status!=0)return false;
        if(!(flags&REGEX_FLAG_U)&&(flags&REGEX_FLAG_I)&&!(v->root_flags&REGEX_FLAG_I)&&v->later_alternative&&node->negated) {
            regex_set actual=adamic_regex_compile_class(r,node->left,flags&~REGEX_FLAG_I);
            if(!adamic_regex_compile_same(adamic_regex_compile_matched(r,expected,flags),actual))return regex_v8_refuse(r,"drops scoped i on a later alternative's negated legacy class","22.2.2.7 CompileAtom and 22.2.2.7.4 UpdateModifiers");
        }
        if(flags&REGEX_FLAG_V) {
            bool empty=false,long_string=false;
            for(size_t i=0;i<expected.string_count;i++){empty|=expected.strings[i].count==0;long_string|=expected.strings[i].count>1;}
            if(expected.range_count>0&&empty&&long_string)return regex_v8_refuse(r,"can repeat an earlier empty match and hang replacement for mixed-length \\q alternatives","22.2.2.7 CompileAtom and 22.2.6.11 RegExp.prototype [ Symbol.replace ] / AdvanceStringIndex");
            regex_set actual=regex_v8_class(r,node->left,v->parser_flags);
            regex_set strings={.strings=actual.strings,.string_count=actual.string_count,.string_capacity=actual.string_capacity};
            strings=adamic_regex_compile_fold(r,strings,flags);actual.strings=strings.strings;actual.string_count=strings.string_count;actual.string_capacity=strings.string_capacity;
            if(node->negated){expected=adamic_regex_compile_negate(r,expected,flags);actual=adamic_regex_compile_negate(r,actual,flags&~REGEX_FLAG_V);}
            if(!adamic_regex_compile_same(adamic_regex_compile_matched(r,expected,flags),actual)) {
                if((v->parser_flags&REGEX_FLAG_I)!=(flags&REGEX_FLAG_I))return regex_v8_modifiers(r);
                return regex_v8_refuse(r,"does not case-fold singleton \\q class strings under iv","22.2.2.9 CompileToCharSet and 22.2.2.10 CompileClassSetString");
            }
        } else if((flags&REGEX_FLAG_U)&&((v->parser_flags&REGEX_FLAG_I)!=(flags&REGEX_FLAG_I))&&regex_v8_word(r,node->left,!(v->parser_flags&REGEX_FLAG_I))) {
            regex_set actual=regex_v8_unicode_class(r,node->left,flags,v->parser_flags);actual=adamic_regex_compile_fold(r,actual,flags);
            if(node->negated){expected=adamic_regex_compile_negate(r,expected,flags);actual=adamic_regex_compile_negate(r,actual,flags);}
            if(!adamic_regex_compile_same(adamic_regex_compile_matched(r,expected,flags),adamic_regex_compile_matched(r,actual,flags)))return regex_v8_modifiers(r);
        }
        break;
    }
    case REGEX_PARSE_CHARACTER:
        if((flags&REGEX_FLAG_U)&&((v->parser_flags&REGEX_FLAG_I)!=(flags&REGEX_FLAG_I))) {
            if((flags&REGEX_FLAG_V)&&node->kind==3) {
                regex_set expected=adamic_regex_compile_character(r,node,flags),actual=adamic_regex_compile_character(r,node,v->parser_flags);
                if(!adamic_regex_compile_same(adamic_regex_compile_matched(r,expected,flags),adamic_regex_compile_matched(r,actual,v->parser_flags)))return regex_v8_modifiers(r);
            } else if(node->kind==2&&node->start+1<r->length) {
                unsigned char byte=r->source[node->start+1];if(byte=='W'||((v->parser_flags&REGEX_FLAG_I)&&(byte=='w'||byte=='W')))return regex_v8_modifiers(r);
            }
        }
        break;
    default:break;
    }
    return r->status==0;
}
/* A disjunction's place in the walk: the flags in force, the later_alternative
 * to restore when it is done, how many alternatives it has begun, the next
 * alternative and the next term of the current one. */
typedef struct {unsigned flags;bool outer;size_t index;const regex_node *alternative,*term;} regex_v8_frame;
/* Terms in source order, each with the flags its groups put in force, over a
 * heap stack. A quantifier or group hands its one child on in place, as the
 * recursion's tail call did; only a disjunction keeps a frame. Each alternative
 * sets later_alternative as it begins, and a finished disjunction restores the
 * value it found, so every term sees what the recursion showed it. parser_flags
 * follows each '(' and is never restored, as V8's parser flags are not. */
static bool regex_v8_visit(regex_v8 *v,const regex_node *node,unsigned flags) {
    regex_context *r=v->result;
    adamic_regex_stack disjunctions;adamic_regex_stack_start(&disjunctions,r,sizeof(regex_v8_frame));
    bool missing=false;
    while(r->status==0) {
        if(node==NULL){missing=true;break;}
        if(node->type==REGEX_PARSE_QUANTIFIER){node=node->left;continue;}
        if(node->type==REGEX_PARSE_GROUP){flags=regex_v8_modified(flags,node);v->parser_flags=flags;node=node->left;continue;}
        if(node->type==REGEX_PARSE_DISJUNCTION) {
            regex_v8_frame *frame=adamic_regex_stack_push(&disjunctions);if(frame==NULL)break;
            *frame=(regex_v8_frame){.flags=flags,.outer=v->later_alternative,.alternative=node->children};
        } else regex_v8_term(v,node,flags);
        node=NULL;
        while(node==NULL && r->status==0 && disjunctions.count!=0) {
            regex_v8_frame *frame=adamic_regex_stack_top(&disjunctions,0);
            if(frame->term!=NULL){node=frame->term;frame->term=node->next;flags=frame->flags;}
            else if(frame->alternative!=NULL){v->later_alternative=frame->outer||frame->index!=0;frame->index++;frame->term=frame->alternative->children;frame->alternative=frame->alternative->next;}
            else{v->later_alternative=frame->outer;adamic_regex_stack_pop(&disjunctions);}
        }
        if(node==NULL)break;
    }
    adamic_regex_stack_free(&disjunctions);
    return !missing && r->status==0;
}
bool adamic_regex_compile_v8_check(regex_context *result) {
    if(result->status!=0)return false;
    regex_v8 state={.result=result,.root_flags=result->flags,.parser_flags=result->flags};
    return regex_v8_visit(&state,result->body,result->flags);
}
adamic_regex_program *adamic_regex_compile_checked(regex_context *result) {
    if(!adamic_regex_compile_v8_check(result))return NULL;
    return adamic_regex_compile_bytecode(result);
}
#endif
