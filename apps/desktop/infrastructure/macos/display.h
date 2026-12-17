#ifndef ORB_DISPLAY_H
#define ORB_DISPLAY_H

#include <stdint.h>

typedef struct {
    uint32_t display;
    int x, y, width, height;
} orb_display;

orb_display orb_canvas_display(void);
void orb_register_display_pill(uintptr_t handle);
char *orb_display_surfaces(int named);
unsigned long long orb_display_ink_revision(void);
void orb_clear_display_ink(void);
int orb_paint_display(orb_display expected, const char *raw, unsigned long long epoch, uintptr_t call);

#endif
