/*
 * pam_laptoplink.c - PAM auth module for laptoplink.
 *
 * The module does exactly one thing: it asks the laptoplink agent (running as
 * the user being authenticated) over a Unix socket whether the user's paired
 * phone approved the unlock. Protocol (docs/pairing-protocol.md, section 7):
 *
 *   > UNLOCK <user> <timeout-seconds>\n
 *   < OK\n                    phone approved
 *   < DENY <reason>\n         phone refused, bad signature, or timed out
 *   < UNAVAILABLE <reason>\n  feature disabled, no phone, or agent error
 *
 * Result mapping:
 *   OK                          -> PAM_SUCCESS
 *   DENY ...                    -> PAM_AUTH_ERR
 *   anything else, timeout,
 *   connect failure, wrong peer -> PAM_AUTHINFO_UNAVAIL
 *
 * Use it as "auth sufficient" while developing (see deploy/pam/laptoplink), so
 * every non-success falls through to the normal password prompt.
 *
 * Options (all optional):
 *   timeout=N     seconds to wait for the phone, default 10, clamped to 1..30
 *   debug         log extra detail at LOG_DEBUG
 *   socket=/path  use another socket path (for tests; default is
 *                 /run/user/<uid>/laptoplink/pam.sock)
 *
 * The module never blocks longer than timeout + 1 s (hard limit: timeout + 2 s).
 * It handles no secrets: the only thing sent is the user name and a number.
 */

#define _GNU_SOURCE

#include <errno.h>
#include <limits.h>
#include <poll.h>
#include <pwd.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/types.h>
#include <sys/un.h>
#include <syslog.h>
#include <time.h>
#include <unistd.h>

#define PAM_SM_AUTH
#define PAM_SM_ACCOUNT
#include <security/pam_modules.h>
#include <security/pam_ext.h>

#define LL_DEFAULT_TIMEOUT 10
#define LL_MIN_TIMEOUT 1
#define LL_MAX_TIMEOUT 30
#define LL_MARGIN_SEC 1   /* wait this long beyond `timeout` for the agent's answer */
#define LL_MAX_LINE 256   /* longest accepted reply line, including the newline */
#define LL_MAX_USER 128   /* longest accepted user name */
#define LL_PWBUF 16384    /* fixed buffer for getpwnam_r */

/* Results of ll_request(). */
enum {
	LL_OK = 0,      /* agent answered OK */
	LL_DENY = 1,    /* agent answered DENY */
	LL_UNAVAIL = 2  /* anything else: no agent, timeout, bad reply, wrong peer */
};

/*
 * ll_request() is static in the real module. The unit tests include this file
 * with -DLL_TEST and call it directly.
 */
#ifdef LL_TEST
#define LL_STATIC
#else
#define LL_STATIC static
#endif

/* ------------------------------------------------------------------------ */
/* Helpers                                                                   */
/* ------------------------------------------------------------------------ */

static long long ll_now_ms(void)
{
	struct timespec ts;

	clock_gettime(CLOCK_MONOTONIC, &ts);
	return (long long)ts.tv_sec * 1000LL + ts.tv_nsec / 1000000L;
}

static int ll_clamp_timeout(long t)
{
	if (t < LL_MIN_TIMEOUT)
		return LL_MIN_TIMEOUT;
	if (t > LL_MAX_TIMEOUT)
		return LL_MAX_TIMEOUT;
	return (int)t;
}

/* A user name is accepted only if it is short and printable without spaces. */
static int ll_user_ok(const char *user)
{
	size_t i;

	if (user == NULL || user[0] == '\0')
		return 0;
	for (i = 0; user[i] != '\0'; i++) {
		unsigned char c = (unsigned char)user[i];

		if (i >= LL_MAX_USER)
			return 0;
		if (c <= 0x20 || c >= 0x7f) /* control chars, space, DEL, non-ASCII */
			return 0;
	}
	return 1;
}

/* Copy `text` into reply, truncated, with anything unprintable turned into '?'. */
static void ll_set_reply(char *reply, size_t replylen, const char *text, size_t n)
{
	size_t i;

	if (reply == NULL || replylen == 0)
		return;
	if (n > replylen - 1)
		n = replylen - 1;
	for (i = 0; i < n; i++) {
		unsigned char c = (unsigned char)text[i];

		reply[i] = (c < 0x20 || c == 0x7f) ? '?' : (char)c;
	}
	reply[n] = '\0';
}

static void ll_set_err(char *reply, size_t replylen, const char *what, int err)
{
	char buf[128];
	char msg[LL_MAX_LINE];
	const char *s = strerror_r(err, buf, sizeof(buf)); /* GNU variant */

	snprintf(msg, sizeof(msg), "%s: %s", what, s);
	ll_set_reply(reply, replylen, msg, strlen(msg));
}

static void ll_set_msg(char *reply, size_t replylen, const char *msg)
{
	ll_set_reply(reply, replylen, msg, strlen(msg));
}

/* ------------------------------------------------------------------------ */
/* Socket client                                                             */
/* ------------------------------------------------------------------------ */

/*
 * Ask the agent listening on `sockpath` to approve an unlock for `user`.
 *
 * `uid` is the uid that must own the listening process (checked with
 * SO_PEERCRED). `timeout` is clamped to 1..30 seconds and is both sent to the
 * agent and used to bound our own wait (timeout + 1 s, in total).
 *
 * `reply` receives the agent's reply line without the newline, or a short
 * error description when no reply arrived. Unprintable bytes become '?', so
 * it is safe to log. Returns LL_OK, LL_DENY or LL_UNAVAIL.
 */
LL_STATIC int ll_request(const char *sockpath, uid_t uid, const char *user,
			 int timeout, char *reply, size_t replylen);

LL_STATIC int ll_request(const char *sockpath, uid_t uid, const char *user,
			 int timeout, char *reply, size_t replylen)
{
	struct sockaddr_un addr;
	struct ucred cred;
	socklen_t credlen = sizeof(cred);
	struct timeval tv;
	char req[LL_MAX_LINE];
	char line[LL_MAX_LINE];
	char text[LL_MAX_LINE];
	size_t n = 0, off = 0, linelen;
	long long deadline;
	int fd = -1, reqlen, result = LL_UNAVAIL;
	char *nl = NULL;

	if (reply == NULL || replylen == 0)
		return LL_UNAVAIL;
	reply[0] = '\0';

	timeout = ll_clamp_timeout(timeout);

	if (!ll_user_ok(user)) {
		ll_set_msg(reply, replylen, "invalid user name");
		return LL_UNAVAIL;
	}
	if (sockpath == NULL || sockpath[0] == '\0' ||
	    strlen(sockpath) >= sizeof(addr.sun_path)) {
		ll_set_msg(reply, replylen, "invalid socket path");
		return LL_UNAVAIL;
	}

	reqlen = snprintf(req, sizeof(req), "UNLOCK %s %d\n", user, timeout);
	if (reqlen < 0 || (size_t)reqlen >= sizeof(req)) {
		ll_set_msg(reply, replylen, "request too long");
		return LL_UNAVAIL;
	}

	deadline = ll_now_ms() + (long long)(timeout + LL_MARGIN_SEC) * 1000LL;

	fd = socket(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0);
	if (fd < 0) {
		ll_set_err(reply, replylen, "socket", errno);
		return LL_UNAVAIL;
	}

	/* Kernel-side timeouts as a second line of defence; the poll() loops
	 * below enforce the overall deadline. */
	tv.tv_sec = timeout + LL_MARGIN_SEC;
	tv.tv_usec = 0;
	(void)setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));
	(void)setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));

	memset(&addr, 0, sizeof(addr));
	addr.sun_family = AF_UNIX;
	memcpy(addr.sun_path, sockpath, strlen(sockpath)); /* length checked above */

	for (;;) {
		if (connect(fd, (struct sockaddr *)&addr, sizeof(addr)) == 0)
			break;
		if (errno == EINTR) {
			if (ll_now_ms() >= deadline) {
				ll_set_msg(reply, replylen, "connect: timed out");
				goto out;
			}
			continue;
		}
		if (errno == EISCONN)
			break;
		if (errno == EAGAIN || errno == EWOULDBLOCK)
			ll_set_msg(reply, replylen, "connect: timed out");
		else
			ll_set_err(reply, replylen, "connect", errno);
		goto out;
	}

	/* The listener must be a process of the user being authenticated. */
	memset(&cred, 0, sizeof(cred));
	if (getsockopt(fd, SOL_SOCKET, SO_PEERCRED, &cred, &credlen) != 0) {
		ll_set_err(reply, replylen, "SO_PEERCRED", errno);
		goto out;
	}
	if (cred.uid != uid) {
		ll_set_msg(reply, replylen, "peer uid mismatch");
		goto out;
	}

	/* Send the request. */
	while (off < (size_t)reqlen) {
		ssize_t w = send(fd, req + off, (size_t)reqlen - off, MSG_NOSIGNAL);

		if (w < 0) {
			if (errno == EINTR) {
				if (ll_now_ms() >= deadline) {
					ll_set_msg(reply, replylen, "send: timed out");
					goto out;
				}
				continue;
			}
			if (errno == EAGAIN || errno == EWOULDBLOCK)
				ll_set_msg(reply, replylen, "send: timed out");
			else
				ll_set_err(reply, replylen, "send", errno);
			goto out;
		}
		off += (size_t)w;
	}

	/* Read one line (partial reads are fine), bounded by the deadline. */
	for (;;) {
		struct pollfd pfd;
		long long left = deadline - ll_now_ms();
		ssize_t r;
		int pr;

		if (left <= 0) {
			ll_set_msg(reply, replylen, "timed out waiting for the agent");
			goto out;
		}
		pfd.fd = fd;
		pfd.events = POLLIN;
		pfd.revents = 0;
		pr = poll(&pfd, 1, left > INT_MAX ? INT_MAX : (int)left);
		if (pr < 0) {
			if (errno == EINTR)
				continue;
			ll_set_err(reply, replylen, "poll", errno);
			goto out;
		}
		if (pr == 0)
			continue; /* the deadline check at the top decides */

		r = recv(fd, line + n, sizeof(line) - n, 0);
		if (r < 0) {
			if (errno == EINTR || errno == EAGAIN || errno == EWOULDBLOCK)
				continue;
			ll_set_err(reply, replylen, "recv", errno);
			goto out;
		}
		if (r == 0) {
			ll_set_msg(reply, replylen, "agent closed the connection without a complete reply");
			goto out;
		}
		n += (size_t)r;
		nl = memchr(line, '\n', n);
		if (nl != NULL)
			break;
		if (n >= sizeof(line)) {
			ll_set_msg(reply, replylen, "reply line too long");
			goto out;
		}
	}

	linelen = (size_t)(nl - line);
	if (linelen > 0 && line[linelen - 1] == '\r')
		linelen--;
	if (memchr(line, '\0', linelen) != NULL) {
		ll_set_msg(reply, replylen, "reply contains a NUL byte");
		goto out;
	}
	memcpy(text, line, linelen);
	text[linelen] = '\0';
	ll_set_reply(reply, replylen, text, linelen);

	if (strcmp(text, "OK") == 0)
		result = LL_OK;
	else if (strncmp(text, "DENY", 4) == 0 && (text[4] == '\0' || text[4] == ' '))
		result = LL_DENY;
	else
		result = LL_UNAVAIL; /* UNAVAILABLE <reason> or garbage */

out:
	if (fd >= 0)
		close(fd);
	return result;
}

/* ------------------------------------------------------------------------ */
/* PAM glue                                                                  */
/* ------------------------------------------------------------------------ */

struct ll_opts {
	int timeout;
	int debug;
	const char *socket; /* NULL: derive from the uid */
};

static void ll_parse_args(pam_handle_t *pamh, int argc, const char **argv,
			  struct ll_opts *o)
{
	int i;

	o->timeout = LL_DEFAULT_TIMEOUT;
	o->debug = 0;
	o->socket = NULL;

	for (i = 0; i < argc; i++) {
		const char *a = argv[i];

		if (a == NULL)
			continue;
		if (strcmp(a, "debug") == 0) {
			o->debug = 1;
		} else if (strncmp(a, "timeout=", 8) == 0) {
			char *end = NULL;
			long v;

			errno = 0;
			v = strtol(a + 8, &end, 10);
			if (errno != 0 || end == a + 8 || *end != '\0') {
				pam_syslog(pamh, LOG_WARNING,
					   "ignoring invalid option \"%s\", using %d",
					   a, LL_DEFAULT_TIMEOUT);
				o->timeout = LL_DEFAULT_TIMEOUT;
			} else {
				o->timeout = ll_clamp_timeout(v);
			}
		} else if (strncmp(a, "socket=", 7) == 0) {
			if (a[7] == '/')
				o->socket = a + 7;
			else
				pam_syslog(pamh, LOG_WARNING,
					   "ignoring socket= option: path must be absolute");
		} else {
			pam_syslog(pamh, LOG_WARNING, "ignoring unknown option \"%s\"", a);
		}
	}
}

PAM_EXTERN int pam_sm_authenticate(pam_handle_t *pamh, int flags, int argc,
				   const char **argv)
{
	struct ll_opts opts;
	struct passwd pwd, *res = NULL;
	char pwbuf[LL_PWBUF];
	char path[sizeof(((struct sockaddr_un *)0)->sun_path)];
	char reply[LL_MAX_LINE];
	const char *user = NULL;
	const char *sockpath;
	int rc;

	(void)flags;

	ll_parse_args(pamh, argc, argv, &opts);

	rc = pam_get_user(pamh, &user, NULL);
	if (rc != PAM_SUCCESS || user == NULL || user[0] == '\0') {
		pam_syslog(pamh, LOG_WARNING, "cannot determine the user name");
		return PAM_AUTHINFO_UNAVAIL;
	}
	if (!ll_user_ok(user)) {
		pam_syslog(pamh, LOG_WARNING, "refusing user name with unsupported characters");
		return PAM_AUTHINFO_UNAVAIL;
	}

	rc = getpwnam_r(user, &pwd, pwbuf, sizeof(pwbuf), &res);
	if (rc != 0 || res == NULL) {
		pam_syslog(pamh, LOG_WARNING, "cannot resolve user \"%s\"", user);
		return PAM_AUTHINFO_UNAVAIL;
	}

	if (opts.socket != NULL) {
		sockpath = opts.socket;
	} else {
		rc = snprintf(path, sizeof(path), "/run/user/%lu/laptoplink/pam.sock",
			      (unsigned long)res->pw_uid);
		if (rc < 0 || (size_t)rc >= sizeof(path)) {
			pam_syslog(pamh, LOG_WARNING, "socket path too long");
			return PAM_AUTHINFO_UNAVAIL;
		}
		sockpath = path;
	}

	if (opts.debug)
		pam_syslog(pamh, LOG_DEBUG, "asking %s to unlock user %s (timeout %d s)",
			   sockpath, user, opts.timeout);

	rc = ll_request(sockpath, res->pw_uid, user, opts.timeout, reply, sizeof(reply));
	switch (rc) {
	case LL_OK:
		if (opts.debug)
			pam_syslog(pamh, LOG_DEBUG, "phone approved the unlock for %s", user);
		return PAM_SUCCESS;
	case LL_DENY:
		pam_syslog(pamh, LOG_WARNING, "unlock denied for %s: %s", user, reply);
		return PAM_AUTH_ERR;
	default:
		pam_syslog(pamh, LOG_WARNING, "phone unlock unavailable for %s: %s", user, reply);
		return PAM_AUTHINFO_UNAVAIL;
	}
}

PAM_EXTERN int pam_sm_setcred(pam_handle_t *pamh, int flags, int argc,
			      const char **argv)
{
	(void)pamh;
	(void)flags;
	(void)argc;
	(void)argv;
	return PAM_SUCCESS;
}

PAM_EXTERN int pam_sm_acct_mgmt(pam_handle_t *pamh, int flags, int argc,
				const char **argv)
{
	(void)pamh;
	(void)flags;
	(void)argc;
	(void)argv;
	return PAM_SUCCESS;
}
