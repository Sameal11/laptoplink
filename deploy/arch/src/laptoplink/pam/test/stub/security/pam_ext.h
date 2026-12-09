/*
 * TEST-ONLY STUB. Not the real <security/pam_ext.h>. Never installed.
 * See pam_appl.h in this directory.
 */
#ifndef LL_STUB_SECURITY_PAM_EXT_H
#define LL_STUB_SECURITY_PAM_EXT_H

#include <security/pam_appl.h>

/* Implemented by the test program (test/test_request.c), not by libpam. */
extern void pam_syslog(const pam_handle_t *pamh, int priority,
		       const char *fmt, ...) __attribute__((format(printf, 3, 4)));

#endif
