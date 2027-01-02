#ifndef MARKSTACK_BRIDGE_H
#define MARKSTACK_BRIDGE_H
#include <stdlib.h>
#include "viva.h"
#include "lithe_native.h"

typedef struct RichRow RichRow;
typedef struct { VivaCall call; uint32_t key; } ToolIcon;
typedef struct {
    ToolIcon tools[9];
    RichRow *rows;
    VivaCall call;
    LitheNativeInvoke invoke;
    uint64_t owner, generation;
    uintptr_t handle;
    VivaScrollState scroll;
    int jump;
    float target;
} Panel;

VivaStatus ms_tool(Panel *, VivaCtx, uint32_t, const char *, uint32_t *);
VivaStatus ms_format_menu(Panel *, VivaCtx, uintptr_t, uint32_t *);
int ms_dark(Panel *, VivaCtx);
uint32_t ms_request(Panel *, uint64_t, const char *, const char *, uint32_t);
void ms_wake(Panel *);
VivaStatus ms_box(Panel *, VivaCtx, uint32_t key, int kind, float grow, float gap,
                  float pad, int reset, uintptr_t children);
VivaStatus ms_label(Panel *, VivaCtx, const char *, uint32_t, float, int);
VivaStatus ms_markdown(Panel *, VivaCtx, uint32_t, const char *, uint32_t, const char *,VivaMarkdownState *);
VivaStatus ms_button(Panel *, VivaCtx, uint32_t, const char *, int, uint32_t *);
VivaStatus ms_input(Panel *, VivaCtx, uint32_t, const char *, const char *, uint32_t, int, int, int, int, VivaInputState *);
VivaStatus ms_reset_field(Panel *, VivaCtx, uint32_t);
int ms_save_shortcut(Panel *, VivaCtx, int);
VivaStatus ms_find_field(Panel *, VivaCtx, uint32_t, const char *, int, VivaInputState *);
uint64_t ms_register(Panel *,VivaCtx,const char *,uint32_t);
void ms_release(Panel *,VivaCtx,uint64_t);
VivaStatus ms_picture(Panel *,VivaCtx,uint64_t,float,float);
VivaStatus ms_paint_picture(Panel *,VivaCtx,uint64_t,float,float,float,float);
float ms_row_x(RichRow *);
float ms_row_y(RichRow *);
RichRow *ms_new_row(Panel *,uintptr_t);
void ms_free_rows(Panel *);
VivaStatus ms_row_layout(RichRow *,VivaCtx,float,uintptr_t);
VivaStatus ms_rich_surface(RichRow *,VivaCtx,int,const char *);
int ms_wrap(Panel *,VivaCtx,const char *,uint32_t,float,float,float,uint32_t *);
float ms_caret(Panel *,VivaCtx,const char *,uint32_t,int,float,float);
VivaStatus ms_glyphs(Panel *,VivaCtx,const char *,uint32_t,float,float,float,float,float,float,uint32_t);
VivaStatus ms_rect(Panel *,VivaCtx,float,float,float,float,uint32_t);
#endif
