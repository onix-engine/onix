#include <stdint.h>

typedef struct OnixTray OnixTray;
typedef void *OnixMenu;

OnixTray *onix_tray_open(const char *title, const uint8_t *rgba, int width, int height, int templateIcon);
int onix_tray_icon(OnixTray *tray, const uint8_t *rgba, int width, int height, int templateIcon);
void onix_tray_close(OnixTray *tray);
void onix_tray_wake(OnixTray *tray);
int onix_tray_next(OnixTray *tray, int wait);

OnixMenu onix_menu_create(void);
void onix_menu_destroy(OnixMenu menu);
int onix_menu_append(OnixTray *tray, OnixMenu menu, int id, const char *label, int disabled, int checked, OnixMenu submenu);
void onix_tray_menu(OnixTray *tray, OnixMenu menu);
