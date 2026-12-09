/*
 * Test driver for pam_laptoplink.c. Test-only; never installed.
 *
 * It #includes the module source with -DLL_TEST so that ll_request() and the
 * static helpers are visible, and it supplies the few libpam functions the
 * module calls (pam_get_user, pam_syslog), so no real libpam is needed.
 *
 *   test_request unit
 *       assertions on helpers (user name check, option parsing, clamping)
 *   test_request req SOCKET TIMEOUT USER UID_DELTA
 *       calls ll_request() against SOCKET as uid (getuid() + UID_DELTA)
 *       and prints "rc=<n> ms=<elapsed> reply=[<text>]"
 *   test_request auth SOCKET TIMEOUT [USER]
 *       calls pam_sm_authenticate() with options socket=SOCKET,timeout=TIMEOUT
 *       and prints "pam=<n> ms=<elapsed>"
 */
#define LL_TEST 1
#include "../pam_laptoplink.c"

#include <assert.h>

static const char *g_user;

int pam_get_user(const pam_handle_t *pamh, const char **user, const char *prompt)
{
	(void)pamh;
	(void)prompt;
	if (g_user == NULL)
		return PAM_CONV_ERR;
	*user = g_user;
	return PAM_SUCCESS;
}

void pam_syslog(const pam_handle_t *pamh, int priority, const char *fmt, ...)
{
	va_list ap;

	(void)pamh;
	fprintf(stderr, "syslog[%d]: ", priority);
	va_start(ap, fmt);
	vfprintf(stderr, fmt, ap);
	va_end(ap);
	fputc('\n', stderr);
}

static int unit(void)
{
	struct ll_opts o;
	const char *a1[] = { "timeout=5", "debug", "socket=/tmp/x.sock" };
	const char *a2[] = { "timeout=0" };
	const char *a3[] = { "timeout=999" };
	const char *a4[] = { "timeout=abc", "bogus", "socket=relative" };
	const char *a5[] = { "timeout=", "timeout=7x" };
	char longuser[LL_MAX_USER + 8];

	assert(ll_clamp_timeout(-5) == 1);
	assert(ll_clamp_timeout(0) == 1);
	assert(ll_clamp_timeout(1) == 1);
	assert(ll_clamp_timeout(10) == 10);
	assert(ll_clamp_timeout(30) == 30);
	assert(ll_clamp_timeout(31) == 30);
	assert(ll_clamp_timeout(1L << 40) == 30);

	assert(ll_user_ok("alice"));
	assert(ll_user_ok("a.b-c_d$"));
	assert(!ll_user_ok(NULL));
	assert(!ll_user_ok(""));
	assert(!ll_user_ok("al ice"));
	assert(!ll_user_ok("alice\n"));
	assert(!ll_user_ok("alice\nUNLOCK root 30"));
	assert(!ll_user_ok("tab\tuser"));
	assert(!ll_user_ok("\x7f"));
	assert(!ll_user_ok("caf\xc3\xa9"));
	memset(longuser, 'a', sizeof(longuser));
	longuser[LL_MAX_USER] = '\0';
	assert(ll_user_ok(longuser));
	longuser[LL_MAX_USER + 1] = '\0';
	longuser[LL_MAX_USER] = 'a';
	assert(!ll_user_ok(longuser));

	ll_parse_args(NULL, 0, NULL, &o);
	assert(o.timeout == 10 && !o.debug && o.socket == NULL);
	ll_parse_args(NULL, 3, a1, &o);
	assert(o.timeout == 5 && o.debug && strcmp(o.socket, "/tmp/x.sock") == 0);
	ll_parse_args(NULL, 1, a2, &o);
	assert(o.timeout == 1);
	ll_parse_args(NULL, 1, a3, &o);
	assert(o.timeout == 30);
	ll_parse_args(NULL, 3, a4, &o);
	assert(o.timeout == 10 && o.socket == NULL && !o.debug);
	ll_parse_args(NULL, 2, a5, &o);
	assert(o.timeout == 10);

	/* ll_request argument checks that need no socket */
	{
		char reply[64];
		char longpath[300];

		memset(longpath, 'x', sizeof(longpath));
		longpath[0] = '/';
		longpath[sizeof(longpath) - 1] = '\0';
		assert(ll_request(longpath, getuid(), "alice", 5, reply, sizeof(reply)) == LL_UNAVAIL);
		assert(ll_request("/nonexistent/pam.sock", getuid(), "al ice", 5, reply, sizeof(reply)) == LL_UNAVAIL);
		assert(strcmp(reply, "invalid user name") == 0);
		assert(ll_request(NULL, getuid(), "alice", 5, reply, sizeof(reply)) == LL_UNAVAIL);
		assert(ll_request("/x", getuid(), "alice", 5, NULL, 0) == LL_UNAVAIL);
	}
	puts("unit: ok");
	return 0;
}

static long long elapsed_ms(long long t0)
{
	return ll_now_ms() - t0;
}

int main(int argc, char **argv)
{
	long long t0;

	if (argc >= 2 && strcmp(argv[1], "unit") == 0)
		return unit();

	if (argc == 6 && strcmp(argv[1], "req") == 0) {
		char reply[LL_MAX_LINE];
		uid_t uid = (uid_t)((long)getuid() + atol(argv[5]));
		int rc;

		t0 = ll_now_ms();
		rc = ll_request(argv[2], uid, argv[4], atoi(argv[3]), reply, sizeof(reply));
		printf("rc=%d ms=%lld reply=[%s]\n", rc, elapsed_ms(t0), reply);
		return 0;
	}

	if ((argc == 4 || argc == 5) && strcmp(argv[1], "auth") == 0) {
		char sockopt[600], timeopt[64];
		const char *pargv[3];
		struct passwd *pw = getpwuid(getuid());
		int rc;

		g_user = argc == 5 ? argv[4] : (pw ? pw->pw_name : "root");
		snprintf(sockopt, sizeof(sockopt), "socket=%s", argv[2]);
		snprintf(timeopt, sizeof(timeopt), "timeout=%s", argv[3]);
		pargv[0] = sockopt;
		pargv[1] = timeopt;
		pargv[2] = "debug";
		t0 = ll_now_ms();
		rc = pam_sm_authenticate(NULL, 0, 3, pargv);
		printf("pam=%d ms=%lld\n", rc, elapsed_ms(t0));
		/* the two trivial entry points */
		assert(pam_sm_setcred(NULL, 0, 0, NULL) == PAM_SUCCESS);
		assert(pam_sm_acct_mgmt(NULL, 0, 0, NULL) == PAM_SUCCESS);
		return 0;
	}

	fprintf(stderr, "usage: see the comment at the top of test_request.c\n");
	return 2;
}
