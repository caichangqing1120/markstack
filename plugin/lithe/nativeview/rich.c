//go:build litheplugin && cgo

#include "bridge.h"
#include <string.h>
#include "_cgo_export.h"

// The host retains layout/paint/input callbacks until the view is destroyed.
// Only native storage and a numeric handle cross the ABI.
struct RichRow {
    Panel *panel;
    struct RichRow *next;
    uintptr_t handle;
    float x, y, height;
};

RichRow *ms_new_row(Panel *p, uintptr_t handle) {
    RichRow *r = calloc(1, sizeof *r);
    if (r) {
        r->panel = p;
        r->handle = handle;
        r->next = p->rows;
        p->rows = r;
    }
    return r;
}

void ms_free_rows(Panel *p) {
    while (p->rows) {
        RichRow *r = p->rows;
        p->rows = r->next;
        msDropRow(r->handle);
        free(r);
    }
}

static VivaStatus VIVA_CALL layout(VivaCtx ctx, uint64_t owner, uint64_t generation,
                                   VivaLayoutInfo *info, void *user) {
    RichRow *r = user;
    VivaCall call = r->panel->call;
    if (info->phase == VIVA_LAYOUT_PHASE_MEASURE_WIDTH) {
        info->result = 1;
    } else if (info->phase == VIVA_LAYOUT_PHASE_MEASURE_HEIGHT) {
        info->result = r->height;
    } else if (info->phase == VIVA_LAYOUT_PHASE_PLACE_WIDTH) {
        r->x = info->x;
        for (uint32_t i=0;i<info->child_count;i++) {
            VivaStatus st = viva_layout_set_width(call,ctx,i,info->width);
            if (st) return st;
            st = viva_layout_set_x(call,ctx,i,info->x);
            if (st) return st;
        }
    } else if (info->phase == VIVA_LAYOUT_PHASE_PLACE_HEIGHT) {
        r->y = info->y;
        for (uint32_t i=0;i<info->child_count;i++) {
            VivaStatus st = viva_layout_set_height(call,ctx,i,info->height);
            if (st) return st;
            st = viva_layout_set_y(call,ctx,i,info->y);
            if (st) return st;
        }
    }
    return VIVA_OK;
}

static VivaStatus VIVA_CALL declare_row(VivaCtx ctx, void *user) {
    return msChildren((uintptr_t)user,ctx);
}

VivaStatus ms_row_layout(RichRow *r,VivaCtx ctx,float height, uintptr_t body) {
    Panel *p=r->panel;
    r->height=height;
    VivaCustomLayoutArgs args={.size=sizeof args,.key=24,.owner=p->owner,.generation=p->generation,
        .on_layout=layout,.layout_user=r,.children=declare_row,.children_user=(void *)body};
    VivaLayoutArgs clip={.size=sizeof clip,.mask=VIVA_LAYOUT_CLIP,.clip=1};
    VivaStatus st=viva_layout(p->call,ctx,&clip);
    if (st) return st;
    return viva_custom_layout(p->call,ctx,&args);
}

static int32_t VIVA_CALL pointer(uint64_t owner,uint64_t generation,const VivaPointerEvent *event,void *user) {
    RichRow *r=user;
    return msRowPointer(r->handle,event->kind,event->button,event->x-r->x,event->y-r->y+r->panel->scroll.offset,event->modifiers,event->click_count);
}

static VivaStatus VIVA_CALL paint(VivaCtx ctx,uint64_t owner,uint64_t generation,
                                   const VivaPaintInfo *info,void *user) {
    RichRow *r=user;
    return msPaintRow(r->handle,r->panel,ctx,info->width,info->height);
}

VivaStatus ms_rich_surface(RichRow *r,VivaCtx ctx,int passive,const char *label) {
    Panel *p=r->panel;
    VivaDrawArgs d={.size=sizeof d,.on_paint=paint,.user=r,.owner=p->owner,.generation=p->generation};
    VivaStatus st=viva_draw(p->call,ctx,&d);
    if (st) return st;
    // When the paragraph cannot be measured, observe width changes without
    // claiming a pointer hit above the native text area.
    if (passive) return viva_column(p->call,ctx,25,0,0,NULL,NULL);
    VivaControlArgs a={.size=sizeof a,.key=25,.role=VIVA_ROLE_GROUP,.cursor=VIVA_CURSOR_TEXT,
        .on_pointer=pointer,.pointer_user=r,.owner=p->owner,.generation=p->generation};
    VivaStr name={label,label?(uint32_t)strlen(label):0,0};
    if (label) { a.label=&name; a.role=VIVA_ROLE_TEXTFIELD; }
    uint32_t state=0;
    return viva_control(p->call,ctx,&a,&state);
}

float ms_caret(Panel *p,VivaCtx ctx,const char *s,uint32_t n,int offset,float size,float weight) {
    VivaStr text={s,n,0};
    VivaTextCaretArgs a={.size=sizeof a,.offset=offset,.text=&text,.style={.font_size=size,.weight=weight}};
    float x=0;
    if (viva_text_caret(p->call,ctx,&a,&x)) return -1;
    return x;
}

VivaStatus ms_glyphs(Panel *p,VivaCtx ctx,const char *s,uint32_t n,float x,float y,float w,float h,float size,float weight,uint32_t color) {
    VivaStr text={s,n,0};
    VivaPaintTextArgs a={.size=sizeof a,.x=x,.y=y,.width=w,.height=h,.font_size=size,.weight=weight,
        .color={.token=color},.text=&text};
    return viva_paint_text(p->call,ctx,&a);
}

VivaStatus ms_rect(Panel *p,VivaCtx ctx,float x,float y,float w,float h,uint32_t color) {
    VivaPaintRectArgs a={.size=sizeof a,.x=x,.y=y,.width=w,.height=h,.color={.token=color}};
    if (!color) a.color=(VivaColor){.r=70,.g=130,.b=240,.a=86};
    return viva_paint_rect(p->call,ctx,&a);
}

// Preserve exact offsets. Never use a truncated or ellipsized line as input.
#include <string.h>
int ms_wrap(Panel *p,VivaCtx ctx,const char *s,uint32_t n,float width,float size,float weight,uint32_t *ends) {
    char buffer[8192+64*8];
    VivaStr text={s,n,0};
    VivaTextWrapArgs a={.size=sizeof a,.max_lines=64,.text=&text,.width=width,
        .style={.font_size=size,.weight=weight},.buffer=buffer,.capacity=sizeof buffer};
    VivaTextList lines={.size=sizeof lines};
    if (viva_text_wrap(p->call,ctx,&a,&lines) || lines.bytes>sizeof buffer || lines.count>64) return 0;
    uint32_t pos=0, at=0;
    for (uint32_t i=0;i<lines.count;i++) {
        if (pos+4>lines.bytes) return 0;
        uint32_t length;
        memcpy(&length,buffer+pos,4);
        pos+=4;
        if (length>n-at || length>lines.bytes-pos || memcmp(s+at,buffer+pos,length)) return 0;
        at+=length;
        pos+=(length+3)&~3u;
        ends[i]=at;
    }
    return at==n ? (int)lines.count : 0;
}

float ms_row_x(RichRow *r) {return r->x;}
float ms_row_y(RichRow *r) {return r->y;}

VivaStatus ms_paint_picture(Panel *p,VivaCtx ctx,uint64_t handle,float x,float y,float width,float height) {
    VivaPaintImageArgs args={.size=sizeof args,.handle=handle,.x=x,.y=y,.width=width,.height=height};
    return viva_paint_image(p->call,ctx,&args);
}
