//go:build litheplugin && cgo

#include "bridge.h"
#include "_cgo_export.h"
#include <string.h>

static VivaStatus VIVA_CALL draw(VivaCtx ctx, void *instance) {
    Panel *p = instance;
    if (!p->handle || !p->invoke) return VIVA_ERR_NOT_ACTIVE;
    return msDraw(p, ctx);
}

static VivaStatus VIVA_CALL stop(void *instance) {
    Panel *p = instance;
    p->invoke = NULL;
    return VIVA_OK;
}

static VivaStatus VIVA_CALL destroy(void *instance) {
    Panel *p = instance;
    if (p->handle) msDestroy(p->handle);
    ms_free_rows(p);
    free(p);
    return VIVA_OK;
}

VIVA_PLUGIN_EXPORT VivaStatus VIVA_CALL viva_plugin_open(VivaCall call, uint64_t abi,
        uint64_t owner, uint64_t generation, const VivaPlugin **table, void **instance) {
    static const VivaPlugin plugin = {VIVA_ABI_MAJOR, VIVA_ABI_MINOR, sizeof(VivaPlugin),
        VIVA_BUILD_ID, 0, draw, stop, destroy};
    if (!call || !table || !instance) return VIVA_ERR_INVALID_ARG;
    if ((abi & UINT64_C(0xffffffffffff)) != VIVA_HOST_ABI(VIVA_ABI_MAJOR, VIVA_ABI_MINOR, VIVA_BUILD_ID, 0))
        return VIVA_ERR_INCOMPATIBLE;
    Panel *p = calloc(1, sizeof *p);
    if (!p) return VIVA_ERR_INTERNAL;
    p->call = call;
    p->owner = owner;
    p->generation = generation;
    *table = &plugin;
    *instance = p;
    return VIVA_OK;
}

// The view serializes edits. It does not queue a second write until Lithe
// delivers the version from the first. Lithe cancels pending calls on teardown.
VIVA_PLUGIN_EXPORT int32_t lithe_native_bind_v2(void *ptr, uint64_t owner, const char *surface,
        const char *locale, LitheNativeInvoke invoke, LitheNativeCancel cancel, uint32_t limit) {
    Panel *p = ptr;
    if (!p || p->handle || owner != p->owner || !invoke || !cancel || !limit || !surface || !locale)
        return LITHE_NATIVE_INVALID;
    p->handle = msNew((char *)surface, (char *)locale);
    if (!p->handle) return LITHE_NATIVE_INVALID;
    p->invoke = invoke;
    return LITHE_NATIVE_OK;
}

VIVA_PLUGIN_EXPORT int32_t lithe_native_editor_title(void *ptr, const char *title) {
    Panel *p = ptr;
    if (!p || !p->handle || !title || !*title) return LITHE_NATIVE_INVALID;
    return msTitle(p->handle, (char *)title);
}

VIVA_PLUGIN_EXPORT int32_t lithe_native_editor_document(void *ptr, const char *document) {
    Panel *p = ptr;
    if (!p || !p->handle || !p->invoke || !document) return LITHE_NATIVE_INVALID;
    return msDocument(p->handle, (char *)document);
}

VIVA_PLUGIN_EXPORT void lithe_native_notify(void *ptr, const char *topic, uint32_t size,
                                           const uint8_t *data, uint32_t len) {
    Panel *p = ptr;
    if (!p || !p->handle || !p->invoke || !topic || !size || size>128 || !data || !len || len>4096) return;
    msNotify(p->handle, (char *)topic, size, (void *)data, len);
}

static void complete(void *ptr, uint64_t id, uint32_t status, const uint8_t *data, uint32_t len) {
    Panel *p = ptr;
    if (p->invoke) msComplete(p->handle, id, status, (void *)data, len);
}

uint32_t ms_request(Panel *p, uint64_t id, const char *name, const char *params, uint32_t len) {
    if (!p->invoke) return LITHE_NATIVE_UNAVAILABLE;
    return p->invoke(p->owner, id, name, (uint32_t)strlen(name), (const uint8_t *)params, len, complete);
}

void ms_wake(Panel *p) {
    viva_request_redraw(p->call, p->owner, p->generation);
}

// Viva invokes these children synchronously inside the original draw.
static VivaStatus VIVA_CALL children(VivaCtx ctx, void *ptr) {
    return msChildren((uintptr_t)ptr, ctx);
}

VivaStatus ms_box(Panel *p, VivaCtx ctx, uint32_t key, int kind, float grow, float gap,
                  float pad, int reset, uintptr_t body) {
    if (kind == 5) {
        VivaLayoutArgs gapLayout={.size=sizeof gapLayout,.mask=VIVA_LAYOUT_HEIGHT|VIVA_LAYOUT_SHRINK,.height=gap,.shrink=0};
        VivaStatus st=viva_layout(p->call,ctx,&gapLayout);
        if (st) return st;
        return viva_column(p->call,ctx,key,0,0,children,(void *)body);
    }
    if (kind == 4) return viva_flow(p->call,ctx,key,grow,gap,children,(void *)body);
    if (kind == 3) return viva_stack(p->call,ctx,key,grow,0,children,(void *)body);
    if (pad > 0) {
        VivaLayoutArgs a = {.size=sizeof a, .mask=VIVA_LAYOUT_PAD_LEFT | VIVA_LAYOUT_PAD_RIGHT |
            VIVA_LAYOUT_PAD_TOP | VIVA_LAYOUT_PAD_BOTTOM, .pad_top=pad, .pad_bottom=pad,
            .pad_left=pad, .pad_right=pad};
        // Align the marker with the text area's first baseline and the
        // Markdown list gutter. Reserve no extra space below the row.
        if (key==13) {
            a.pad_left=10;
            a.pad_bottom=a.pad_right=0;
        }
        if (key==3) {
            a.mask |= VIVA_LAYOUT_MAX_WIDTH;
            a.max_width=852;
            a.pad_left=a.pad_right=30;
            a.pad_bottom=5;
        }
        VivaStatus st = viva_layout(p->call, ctx, &a);
        if (st) return st;
    }
    if (key==6 && kind==1) {
        VivaLayoutArgs l={.size=sizeof l,.mask=VIVA_LAYOUT_ITEMS|VIVA_LAYOUT_HEIGHT|VIVA_LAYOUT_SHRINK,
            .items=VIVA_ALIGN_CENTER,.height=30,.shrink=0};
        VivaStatus st=viva_layout(p->call,ctx,&l);
        if (st) return st;
    }
    if (kind == 1) return viva_row(p->call,ctx,key,grow,gap,children,(void *)body);
    if (kind == 2) {
        VivaScrollArgs a = {.size=sizeof a, .key=key, .grow=grow, .gap=gap,
            .direction=VIVA_SCROLL_DIRECTION_VERTICAL, .children=children, .user=(void *)body,
            .flags=VIVA_SCROLL_FLAG_SCROLLBARS | (reset ? VIVA_SCROLL_FLAG_SET_OFFSET : 0)};
        if (key!=4) return viva_scroll(p->call,ctx,&a,NULL);
        if (p->jump) {
            a.flags |= VIVA_SCROLL_FLAG_SET_OFFSET;
            a.offset=p->target;
            p->jump=0;
        }
        p->scroll.size=sizeof p->scroll;
        return viva_scroll(p->call,ctx,&a,&p->scroll);
    }
    return viva_column(p->call,ctx,key,grow,gap,children,(void *)body);
}

VivaStatus ms_label(Panel *p, VivaCtx ctx, const char *v, uint32_t n, float size, int muted) {
    VivaStr text={v,n,0};
    VivaParagraphArgs a={.size=sizeof a, .text=&text, .font_size=size,
        .mask=VIVA_TEXT_FONT_SIZE | VIVA_TEXT_WEIGHT | VIVA_TEXT_MAX_LINES | VIVA_TEXT_COLOR,
        .weight=muted ? 0 : .23f, .max_lines=3,
        .color={.token=muted ? VIVA_COLOR_MUTED_FOREGROUND : VIVA_COLOR_FOREGROUND}};
    return viva_paragraph(p->call,ctx,&a);
}

VivaStatus ms_markdown(Panel *p, VivaCtx ctx, uint32_t key, const char *v, uint32_t n, const char *label,VivaMarkdownState *state) {
    VivaStr text={v,n,0}, name={label,(uint32_t)strlen(label),0};
    VivaMarkdownArgs a={.size=sizeof a,.key=key,.source=&text,.label=&name,.font_size=16,.line_height=26};
    state->size=sizeof *state;
    return viva_markdown(p->call,ctx,&a,state);
}

// Keep a real, named button for keyboard activation and accessibility.
// Let the rendered text determine the size of the stack. The transparent
// button on top provides a full-width click target and a keyboard label.
static VivaStatus edit_surface(Panel *p,VivaCtx ctx) {
    VivaLayoutArgs layout={.size=sizeof layout,.mask=VIVA_LAYOUT_SELF|VIVA_LAYOUT_MIN_HEIGHT,
                           .self=VIVA_ALIGN_STRETCH,.min_height=30};
    VivaStatus st=viva_layout(p->call,ctx,&layout);
    if(st) return st;
    VivaStyleArgs style={.size=sizeof style,.mask=VIVA_STYLE_FOREGROUND|VIVA_STYLE_BACKGROUND,
                         .foreground={.token=VIVA_COLOR_LITERAL,.a=0},.background={.token=VIVA_COLOR_LITERAL,.a=0}};
    return viva_style(p->call,ctx,&style);
}

VivaStatus ms_button(Panel *p, VivaCtx ctx, uint32_t key, const char *label, int primary, uint32_t *click) {
    if (primary == 2) {
        VivaStatus st=edit_surface(p,ctx);
        if (st) return st;
    }
    return viva_button_variant(p->call,ctx,key,primary == 1 ? VIVA_BUTTON_PRIMARY : VIVA_BUTTON_GHOST,
                               label,(uint32_t)strlen(label),click);
}

// Viva retains the editor and its undo stack by form path. A different
// field kind at the same path retires that editor before a new session.
// Reuse a bounded set of row paths instead of allocating a key per edit.
VivaStatus ms_reset_field(Panel *p, VivaCtx ctx, uint32_t key) {
    VivaLayoutArgs layout={.size=sizeof layout, .mask=VIVA_LAYOUT_HEIGHT|VIVA_LAYOUT_WIDTH,
                           .height=0, .width=0};
    VivaStatus st=viva_layout(p->call,ctx,&layout);
    if (st) return st;
    VivaTextInputArgs a={.size=sizeof a,.key=key,.flags=VIVA_INPUT_DISABLED|VIVA_INPUT_READONLY,
                         .owner=p->owner,.generation=p->generation};
    VivaInputState state={.size=sizeof state};
    return viva_text_field(p->call,ctx,&a,&state);
}

VivaStatus ms_input(Panel *p, VivaCtx ctx, uint32_t key, const char *label, const char *seed,
                    uint32_t n, int focus, int start, int end, int compact, VivaInputState *state) {
    VivaStr text={seed,n,0}, name={label,(uint32_t)strlen(label),0};
    VivaTextInputArgs a={.size=sizeof a,.key=key,.label=&name,.value=seed ? &text : NULL,
        .owner=p->owner,.generation=p->generation};
    if (start >= 0 && end >= start) {
        a.flags = VIVA_INPUT_SET_SELECTION;
        a.selection_start = (uint32_t)start;
        a.selection_end = (uint32_t)end;
    }
    if (focus) {
        VivaFocusArgs f={.size=sizeof f,.mask=VIVA_FOCUS_REQUEST,.owner=p->owner,.generation=p->generation};
        VivaStatus st=viva_focus(p->call,ctx,&f);
        if (st) return st;
    }
    // Keep the host-owned text area for IME, undo and accessibility, while
    // making its surface read like the document canvas.
    VivaStyleArgs style={.size=sizeof style,.mask=VIVA_STYLE_BACKGROUND|VIVA_STYLE_BORDER_WIDTH|VIVA_STYLE_RADIUS,
        .background={.token=VIVA_COLOR_LITERAL,.a=0}, .border_width=0, .radius=0};
    if (compact) {
        float h=compact==1?34:compact;
        VivaLayoutArgs layout={.size=sizeof layout,.mask=VIVA_LAYOUT_HEIGHT|VIVA_LAYOUT_MIN_HEIGHT|VIVA_LAYOUT_MAX_HEIGHT|
            VIVA_LAYOUT_PAD_LEFT|VIVA_LAYOUT_PAD_RIGHT|VIVA_LAYOUT_PAD_TOP|VIVA_LAYOUT_PAD_BOTTOM,
            .pad_left=5,.pad_right=5,.pad_top=5,.pad_bottom=3,.height=h,.min_height=h,.max_height=h};
        VivaStatus sized=viva_layout(p->call,ctx,&layout);
        if(sized) return sized;
    }
    VivaStatus styled=viva_style(p->call,ctx,&style);
    if (styled) return styled;
    state->size=sizeof *state;
    return viva_text_area(p->call,ctx,&a,state);
}

// Register only on frames in which the text area has keyboard focus.
// A competing page shortcut must never take down the native view.
int ms_save_shortcut(Panel *p, VivaCtx ctx, int custom) {
    VivaStr chord={"s",1,0};
    VivaShortcutArgs a={.size=sizeof a, .key=501, .flags=VIVA_SHORTCUT_PRIMARY,
        .modifiers=custom ? VIVA_MODIFIER_ALT : 0,
        .owner=p->owner, .generation=p->generation, .chord=&chord};
    uint32_t result=0;
    return viva_shortcut(p->call,ctx,&a,&result)==VIVA_OK &&
        (result & VIVA_SHORTCUT_TRIGGERED) != 0;
}

// Optional host extension. Acknowledge only a bound, editable document.
// The actual save runs after sampling this frame's text and IME state.
VIVA_PLUGIN_EXPORT int32_t lithe_native_editor_save(void *ptr) {
    Panel *p = ptr;
    if (!p || !p->handle || !p->invoke || !msEditorSave(p->handle)) return LITHE_NATIVE_UNAVAILABLE;
    ms_wake(p);
    return LITHE_NATIVE_OK;
}

VIVA_PLUGIN_EXPORT int32_t lithe_native_find(void *ptr) {
    Panel *p = ptr;
    if (!p || !p->handle || !p->invoke || !msFind(p->handle)) return LITHE_NATIVE_UNAVAILABLE;
    ms_wake(p);
    return LITHE_NATIVE_OK;
}

VivaStatus ms_find_field(Panel *p, VivaCtx ctx, uint32_t key, const char *label, int focus, VivaInputState *state) {
    VivaStr name={label,(uint32_t)strlen(label),0};
    VivaLayoutArgs layout={.size=sizeof layout,.mask=VIVA_LAYOUT_GROW|VIVA_LAYOUT_MIN_WIDTH,
                           .grow=1,.min_width=80};
    VivaStatus layout_status=viva_layout(p->call,ctx,&layout);
    if (layout_status) return layout_status;
    VivaTextInputArgs a={.size=sizeof a,.key=key,.label=&name,.placeholder=&name,
        .owner=p->owner,.generation=p->generation};
    if (focus) {
        VivaFocusArgs f={.size=sizeof f,.mask=VIVA_FOCUS_REQUEST,.owner=p->owner,.generation=p->generation};
        VivaStatus st=viva_focus(p->call,ctx,&f);
        if (st) return st;
    }
    state->size=sizeof *state;
    return viva_text_field(p->call,ctx,&a,state);
}

uint64_t ms_register(Panel *p,VivaCtx ctx,const char *bytes,uint32_t len){
    VivaStr data={bytes,len,0};
    VivaImageRegisterArgs args={.size=sizeof args,.kind=VIVA_IMAGE_BYTES,.data=&data};
    uint64_t handle=0;
    return viva_image_register(p->call,ctx,&args,&handle)==VIVA_OK ? handle : 0;
}

void ms_release(Panel *p,VivaCtx ctx,uint64_t handle){
    if(handle) viva_image_release(p->call,ctx,handle);
}

VivaStatus ms_picture(Panel *p,VivaCtx ctx,uint64_t handle,float width,float height){
    VivaLayoutArgs layout={.size=sizeof layout,.mask=VIVA_LAYOUT_WIDTH|VIVA_LAYOUT_HEIGHT,
                           .width=width,.height=height};
    VivaStatus st=viva_layout(p->call,ctx,&layout);
    if(st) return st;
    return viva_image(p->call,ctx,handle);
}
