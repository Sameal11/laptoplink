/*
 * TEST-ONLY STUB. Not the real <security/pam_appl.h>. Never installed.
 *
 * Declares just enough of Linux-PAM for pam/pam_laptoplink.c to compile and be
 * unit-tested on a machine without libpam headers (make -C pam test). The
 * numeric values match Linux-PAM's _pam_types.h. The real build (make -C pam)
 * uses the system headers and does not look in this directory.
 */
#ifndef LL_STUB_SECURITY_PAM_APPL_H
#define LL_STUB_SECURITY_PAM_APPL_H

typedef struct pam_handle pam_handle_t;

#define PAM_SUCCESS            0
#define PAM_SYSTEM_ERR         4
#define PAM_BUF_ERR            5
#define PAM_AUTH_ERR           7
#define PAM_AUTHINFO_UNAVAIL   9
#define PAM_USER_UNKNOWN      10
#define PAM_CONV_ERR          19
#define PAM_IGNORE            25

#endif
