#ifndef LOFT_WIN_IMPORT_H
#define LOFT_WIN_IMPORT_H
#include "profile.h"

/* A decision never modifies disk, prefs or a live connection. */
enum { IMPORT_CANCEL, IMPORT_REPLACE, IMPORT_COPY };
typedef int (*ImportConflict)(const LoftProfile *saved, const LoftProfile *incoming);
typedef struct {
    int count, selected, target[LOFT_PROFILES];
} ImportPlan;
const char *store_plan_import(LoftParsed *ps, int n, ImportPlan *plan, ImportConflict choose);
int store_commit_import(LoftParsed *ps, const ImportPlan *plan);
int store_unique_id(LoftParsed *batch, int index);
int store_write_profile(const LoftParsed *p);
int store_write_prefs(const LoftPrefs *p);
#endif
