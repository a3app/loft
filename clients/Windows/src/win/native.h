#ifndef LOFT_NATIVE_H
#define LOFT_NATIVE_H

#include "common.h"
#include <commctrl.h>

/* Child IDs are separate from logical commands and the shared edit IDs. */
enum { NATIVE_TABS = 1100, NATIVE_ZONES, NATIVE_SETS, NATIVE_PROFILES, NATIVE_PROGRESS, NATIVE_ICON, NATIVE_HEART,
       NATIVE_PAGE };
#define WM_LOFT_CHOICE (WM_APP + 18)

DWORD native_style(int kind);
void native_attach(Win *w);
void native_detach(Win *w);
void native_fit(Win *w, RECT work);
void native_resize(Win *w);
void native_sizing(Win *w);
void native_scroll(Win *w, int action);
int native_key(Win *w, MSG *msg);
void native_command(Win *w, HWND child, int code);
void native_notify(Win *w, NMHDR *note);
void native_select(Win *w, int id, int value);
void native_sync(Win *w);
HFONT native_font(HFONT f);
void native_text(Win *w, int x, int y, int width, int height, const char *label, unsigned fmt, HFONT font);
void native_line(Win *w, int x, int y, int width);
void native_icon(Win *w, int x, int y, int size);
void native_heart(Win *w, int x, int y, int unit);
void paint_heart(HDC dc, int x, int y, int unit, HBRUSH brush);
void ui_heart(int x, int y, int unit);
void native_progress(Win *w, int x, int y, int width, int percent);
void native_edit(Win *w, HWND ed, int x, int y, int width, int height);
void native_button(Win *w, int id, int x, int y, int width, int height, const char *label, int check);
RECT native_settings_page(Win *w, int width, int height);
void native_settings_footer(Win *w, int width, int height, RECT page, int content);
void native_hint(Win *w, int id, const char *text);
int native_combo_item(UINT msg, LPARAM lp);
HWND native_combo(Win *w, int id, int x, int y, int width);
void native_option(HWND combo, int row, int value, const char *label);
void native_options_end(HWND combo, int count, int selected);
HWND native_list(Win *w, int id, int x, int y, int width, int height);
void native_row(HWND list, int row, int command, const char *text, const char *rate);
void native_rows_end(HWND list, int count, int selection);
void native_popup(HWND anchor, int profiles);
HMENU native_menu(int profiles);
int chrome_same_target(Win *w, int id, int remember);
void ui_combo(Win *w, int id, int x, int y, int width);
void ui_choose(Win *owner, int id, int index);

#endif
