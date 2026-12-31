#ifndef LOFT_STORE_TX_H
#define LOFT_STORE_TX_H
/* A batch adds up to 32 profile/key pairs plus the preference file. */
enum { ST_PROFILE = 1, ST_KEY, ST_SESSION, ST_PREFS, ST_LEGACY_ACTIVE };
typedef struct {
    unsigned char kind, existed;
    char id[LOFT_ID];
} StoreEntry;
typedef struct {
    StoreEntry items[2 * LOFT_PROFILES + 1];
    unsigned count;
    int adding; /* Imported or newly created IDs must still be free under the lock. */
    HANDLE lock;
} StoreTxn;
int store_recover(void);
int store_track(StoreTxn *t, int kind, const char *id);
int store_begin(StoreTxn *t);
int store_finish(StoreTxn *t, int commit);
#endif
