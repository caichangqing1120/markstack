#ifndef MARKSTACK_BRIDGE_H
#define MARKSTACK_BRIDGE_H
#include <stdlib.h>
#include "viva.h"
#include "lithe_native.h"

typedef struct {
    VivaCall call;
    LitheNativeInvoke invoke;
    uint64_t owner, generation;
    uintptr_t handle;
} Panel;

uint32_t ms_request(Panel *, uint64_t, const char *, const char *, uint32_t);
void ms_wake(Panel *);
VivaStatus ms_edit_anchor(Panel *, VivaCtx);
VivaStatus ms_reveal_editor(Panel *, VivaCtx, uint32_t);
VivaStatus ms_box(Panel *, VivaCtx, uint32_t key, int kind, float grow, float gap,
                  float pad, int reset, uintptr_t children);
VivaStatus ms_label(Panel *, VivaCtx, const char *, uint32_t, float, int);
VivaStatus ms_markdown(Panel *, VivaCtx, uint32_t, const char *, uint32_t, const char *,VivaMarkdownState *);
VivaStatus ms_button(Panel *, VivaCtx, uint32_t, const char *, int, uint32_t *);
VivaStatus ms_input(Panel *, VivaCtx, uint32_t, const char *, const char *, uint32_t, int, int, int, int, VivaInputState *);
VivaStatus ms_reset_field(Panel *, VivaCtx, uint32_t);
int ms_save_shortcut(Panel *, VivaCtx);
VivaStatus ms_find_field(Panel *, VivaCtx, uint32_t, const char *, int, VivaInputState *);
VivaStatus ms_list(Panel *,VivaCtx,uint32_t,uintptr_t);
uint64_t ms_register(Panel *,VivaCtx,const char *,uint32_t);
void ms_release(Panel *,VivaCtx,uint64_t);
VivaStatus ms_picture(Panel *,VivaCtx,uint64_t,float,float);
#endif
