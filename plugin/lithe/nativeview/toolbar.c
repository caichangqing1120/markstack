//go:build litheplugin && cgo

#include "bridge.h"
#include "_cgo_export.h"
#include <string.h>

// Keep the host's real buttons for keyboard activation and accessibility.
// Only the artwork lives here, in the same 24-unit grid as the desktop UI.
#define M(x,y) {VIVA_PATH_MOVE,x,y}
#define L(x,y) {VIVA_PATH_LINE,x,y}
#define Q(x,y,a,b) {VIVA_PATH_QUAD,x,y,a,b}
#define Z {VIVA_PATH_CLOSE}
static const VivaPathCommand pencil[]={M(4,16),L(16,4),Q(20,8,22,2),L(8,20),L(3,21),Z,M(14,6),L(18,10)};
static const VivaPathCommand book[]={M(12,6),Q(2,4,7,3),L(2,19),Q(12,21,7,18),Q(22,19,17,18),L(22,4),Q(12,6,17,3),L(12,21)};
static const VivaPathCommand save[]={M(4,3),L(16,3),L(21,8),L(21,20),Q(20,21,21,21),L(4,21),Q(3,20,3,21),L(3,4),Q(4,3,3,3),Z,M(8,3),L(8,9),L(15,9),L(15,3),M(7,21),L(7,14),L(17,14),L(17,21)};
static const VivaPathCommand code[]={M(7,6),L(1.5,12),L(7,18),M(17,6),L(22.5,12),L(17,18),M(14,3),L(10,21)};
static const VivaPathCommand refresh[]={M(20.5,9),Q(12,3,18,3),Q(3,10,4,3),M(20.5,4),L(20.5,9),L(15.5,9),M(3.5,15),Q(12,21,6,21),Q(21,14,20,21),M(3.5,20),L(3.5,15),L(8.5,15)};
static const VivaPathCommand search[]={M(17,10),Q(10,3,17,3),Q(3,10,3,3),Q(10,17,3,17),Q(17,10,17,17),Z,M(15,15),L(21,21)};
static const VivaPathCommand done[]={M(3,12),L(9,18),L(21,5)};
static const VivaPathCommand format[]={M(2,19),L(8,4),L(14,19),M(4.5,13),L(11.5,13),M(16,12),Q(22,13,22,9),L(22,19),M(22,15),Q(15.5,17,15,14),Q(22,18,16,21)};
#define ICON(k,shape) case k: a.commands=shape; a.command_count=sizeof(shape)/sizeof(*shape); break

static VivaStatus VIVA_CALL paint_tool(VivaCtx ctx, uint64_t owner, uint64_t generation,
                                      const VivaPaintInfo *info, void *user) {
    const ToolIcon *icon=user;
    const int hot=info->state&(VIVA_STATE_HOVERED|VIVA_STATE_FOCUSED|VIVA_STATE_PRESSED);
    VivaPaintPathArgs a={.size=sizeof a,.view_box=24,.cap=VIVA_CAP_ROUND,.join=VIVA_JOIN_ROUND,
        .x=(info->width-17)/2,.y=(info->height-17)/2,.width=17,.height=17,.stroke_width=1.75f,
        .stroke={.token=hot?VIVA_COLOR_FOREGROUND:VIVA_COLOR_MUTED_FOREGROUND}};
    switch (icon->key) {
        ICON(1,pencil);
        ICON(2,book);
        ICON(3,save);
        ICON(4,code);
        ICON(5,refresh);
        ICON(7,search);
        ICON(8,done);
        ICON(80,format);
        default: return VIVA_ERR_INVALID_ARG;
    }
    return viva_paint_path(icon->call,ctx,&a);
}

VivaStatus ms_tool(Panel *p,VivaCtx ctx,uint32_t key,const char *label,uint32_t *click) {
    uint32_t slot=key==80?0:key;
    if (slot>=9) return VIVA_ERR_INVALID_ARG;
    ToolIcon *icon=&p->tools[slot];
    icon->call=p->call;
    icon->key=key;
    VivaLayoutArgs l={.size=sizeof l,.mask=VIVA_LAYOUT_WIDTH|VIVA_LAYOUT_MIN_WIDTH|VIVA_LAYOUT_MAX_WIDTH|
        VIVA_LAYOUT_HEIGHT|VIVA_LAYOUT_MIN_HEIGHT|VIVA_LAYOUT_MAX_HEIGHT|VIVA_LAYOUT_CLIP|
        VIVA_LAYOUT_PAD_LEFT|VIVA_LAYOUT_PAD_RIGHT|VIVA_LAYOUT_PAD_TOP|VIVA_LAYOUT_PAD_BOTTOM,
        .width=30,.min_width=30,.max_width=30,.height=30,.min_height=30,.max_height=30,.clip=1};
    VivaStatus st=viva_layout(p->call,ctx,&l);
    if (st) return st;
    VivaStyleArgs s={.size=sizeof s,.mask=VIVA_STYLE_FOREGROUND|VIVA_STYLE_RADIUS,
        .foreground={.token=VIVA_COLOR_LITERAL,.a=0},.radius=6};
    if ((st=viva_style(p->call,ctx,&s))) return st;
    if ((st=viva_tooltip(p->call,ctx,VIVA_TOOLTIP_SIDE_BOTTOM,label,(uint32_t)strlen(label)))) return st;
    VivaDrawArgs d={.size=sizeof d,.on_paint=paint_tool,.user=icon,.owner=p->owner,.generation=p->generation};
    if ((st=viva_draw(p->call,ctx,&d))) return st;
    return viva_button_variant(p->call,ctx,key,VIVA_BUTTON_GHOST,label,(uint32_t)strlen(label),click);
}

static VivaStatus VIVA_CALL format_body(VivaCtx ctx,void *body) {
    return msChildren((uintptr_t)body,ctx);
}

VivaStatus ms_format_menu(Panel *p,VivaCtx ctx,uintptr_t body,uint32_t *state) {
    VivaPopoverArgs a={.size=sizeof a,.key=84,.anchor_key=80,.open=1,.width=304,
        .offset=5,.padding=8,.margin=8,.align=VIVA_ALIGN_END,.side=VIVA_POPOVER_BOTTOM,
        .flags=VIVA_POPOVER_KEEP_OPEN_ON_ANCHOR|VIVA_POPOVER_INSTANT,
        .body=format_body,.user=(void *)body};
    return viva_popover(p->call,ctx,&a,state);
}

int ms_dark(Panel *p,VivaCtx ctx) {
    VivaThemeArgs a={.size=sizeof a};
    VivaThemeInfo info={.size=sizeof info};
    return !viva_theme(p->call,ctx,&a,&info) && (info.flags&VIVA_THEME_DARK);
}
