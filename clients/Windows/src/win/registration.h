#ifndef LOFT_REGISTRATION_H
#define LOFT_REGISTRATION_H
#include "install.h"

typedef struct Registration Registration;
Registration *registration_save(const wchar_t *work);
int registration_apply(Registration *reg, const wchar_t *dir, InstallMode mode, int assoc);
int registration_finish(Registration *reg, int commit);
void registration_clear_user(const wchar_t *dir);

#endif
