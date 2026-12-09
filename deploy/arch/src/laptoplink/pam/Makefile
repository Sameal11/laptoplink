# pam_laptoplink - PAM module for laptoplink phone unlock.
#
#   make            build pam_laptoplink.so against the system libpam headers
#   make test       run the tests with test-only stub headers (no libpam needed)
#   make install    install to $(DESTDIR)$(SECURITYDIR) (default /usr/lib/security)
#   make clean
#
# CC and CFLAGS can be overridden, for example: make CFLAGS="-O2 -g".

CC       ?= gcc
CFLAGS   ?= -O2
SECURITYDIR ?= /usr/lib/security
PYTHON   ?= python3

WARN     := -Wall -Wextra
MODFLAGS := -fPIC $(WARN)

MODULE := pam_laptoplink.so
SRC    := pam_laptoplink.c

.PHONY: all test install clean

all: $(MODULE)

$(MODULE): $(SRC)
	$(CC) $(CFLAGS) $(MODFLAGS) $(LDFLAGS) -shared -o $@ $< -lpam

# The test driver #includes the module source and replaces the two libpam calls
# (pam_get_user, pam_syslog). It compiles against test/stub, never the system
# headers, so it works without libpam development files. -Werror keeps the
# module warning-free.
test/test_request: test/test_request.c $(SRC) test/stub/security/pam_appl.h \
		test/stub/security/pam_modules.h test/stub/security/pam_ext.h
	$(CC) $(CFLAGS) $(WARN) -Werror -g -I test/stub -o $@ $<

test: test/test_request
	PYTHON=$(PYTHON) ./test/run_tests.sh ./test/test_request

install: $(MODULE)
	install -D -m 755 $(MODULE) $(DESTDIR)$(SECURITYDIR)/$(MODULE)

clean:
	rm -f $(MODULE) test/test_request
