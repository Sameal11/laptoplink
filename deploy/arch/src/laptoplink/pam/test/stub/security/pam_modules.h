/*
 * TEST-ONLY STUB. Not the real <security/pam_modules.h>. Never installed.
 * See pam_appl.h in this directory.
 */
#ifndef LL_STUB_SECURITY_PAM_MODULES_H
#define LL_STUB_SECURITY_PAM_MODULES_H

#include <security/pam_appl.h>

#ifndef PAM_EXTERN
#define PAM_EXTERN extern
#endif

/* Implemented by the test program (test/test_request.c), not by libpam. */
extern int pam_get_user(const pam_handle_t *pamh, const char **user,
			const char *prompt);

#ifdef PAM_SM_AUTH
PAM_EXTERN int pam_sm_authenticate(pam_handle_t *pamh, int flags, int argc,
				   const char **argv);
PAM_EXTERN int pam_sm_setcred(pam_handle_t *pamh, int flags, int argc,
			      const char **argv);
#endif

#ifdef PAM_SM_ACCOUNT
PAM_EXTERN int pam_sm_acct_mgmt(pam_handle_t *pamh, int flags, int argc,
				const char **argv);
#endif

#endif
