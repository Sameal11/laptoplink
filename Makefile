# laptoplink - top-level Makefile.
#
#   make proto     regenerate Go code from proto/ (scripts/gen-proto.sh)
#   make agent     build bin/agentd and bin/agentctl
#   make pam       build pam/pam_laptoplink.so
#   make android   build the debug APK (./gradlew assembleDebug in android/)
#   make test      go test for both modules, then the PAM tests
#   make all       proto + agent + pam
#   make install   install agentd/agentctl to ~/.local/bin and the systemd user unit
#   make package   build and install the Arch package (makepkg -si in deploy/arch)
#   make clean     remove build output
#
# Not part of `make all`: android (needs the Android SDK) and test.

.DEFAULT_GOAL := all

GO       ?= go
BINDIR   ?= $(HOME)/.local/bin
UNITDIR  ?= $(HOME)/.config/systemd/user
OUT      := $(CURDIR)/bin
GOFLAGS_BUILD ?= -trimpath

.PHONY: all proto agent pam android test install clean package

all: proto agent pam

proto:
	./scripts/gen-proto.sh

agent:
	mkdir -p $(OUT)
	$(GO) -C agent    build $(GOFLAGS_BUILD) -o $(OUT)/agentd   ./cmd/agentd
	$(GO) -C agentctl build $(GOFLAGS_BUILD) -o $(OUT)/agentctl ./cmd/agentctl

pam:
	$(MAKE) -C pam

android:
	@if [ ! -x android/gradlew ]; then \
		echo "android/gradlew not found (or not executable)." >&2; \
		echo "Generate the Gradle wrapper once with:  cd android && gradle wrapper" >&2; \
		echo "(needs Gradle and the Android SDK; or open android/ in Android Studio, which creates it)." >&2; \
		exit 1; \
	fi
	cd android && ./gradlew assembleDebug

test:
	$(GO) -C agent    test ./...
	$(GO) -C agentctl test ./...
	$(MAKE) -C pam test

# Same steps as section 13 of the guide. The PAM module is NOT installed here:
# it is loaded by root, so install it deliberately with `sudo make -C pam install`
# after reading deploy/pam/laptoplink and docs/recovery-runbook.md.
install: agent
	mkdir -p $(BINDIR) $(UNITDIR)
	install -m 755 $(OUT)/agentd   $(BINDIR)/agentd
	install -m 755 $(OUT)/agentctl $(BINDIR)/agentctl
	install -m 644 deploy/systemd/laptoplink-agent.service $(UNITDIR)/laptoplink-agent.service
	-systemctl --user daemon-reload
	@echo
	@echo "Installed to $(BINDIR) and $(UNITDIR)."
	@echo "Start it with:  systemctl --user enable --now laptoplink-agent.service"
	@echo "Make sure $(BINDIR) is in your PATH to run agentctl."

clean:
	rm -rf $(OUT)
	$(MAKE) -C pam clean

package:
	cd deploy/arch && makepkg -si
