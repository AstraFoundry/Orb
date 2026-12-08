#ifndef ORB_GUIDE_H
#define ORB_GUIDE_H

#include <stddef.h>

typedef struct {
    int running;
    int visible;
    int frontmost;
    double x, y, width, height;
} orb_settings_window;

void orb_find_settings_window(orb_settings_window *out);
int orb_app_bundle(char *out, size_t size);
int orb_microphone_granted(void);
int orb_screen_recording_granted(void);
int orb_accessibility_granted(void);
int orb_microphone_status(void);
int orb_responsible_app(char *out, size_t size);
int orb_app_icon_png(const char *path, int px, void **out, size_t *len);

#endif
