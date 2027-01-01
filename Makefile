.PHONY: build test vet fmt lint vuln check race cover flaky fuzz gallery api app-design app-design-check app-test app-gallery app-uitest app-check

# The version shown by `sulky --version`, api.version and the shims'
# started records; tags look like v1.2.0.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

# Run by an agent in a sulky session, the tests' own git commands would
# take that session's hooks and trailers (supervisor.WriteGitHooks).
unexport SULKY_SESSION_ID SULKY_TURN_FILE SULKY_ASSISTED_FILE GIT_CONFIG_COUNT

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/sulky ./cmd/sulky

# Release archives for Linux, the headless tier (docs/guide/linux.md):
# dist/sulky-<VERSION>-linux-<arch>.tar.gz for amd64 and arm64, each a
# folder with the binary (no cgo: modernc sqlite is pure Go), LICENSE,
# README.md and the Linux guide, and dist/SHA256SUMS over the archives
# (`sha256sum -c SHA256SUMS` checks them). The version is stamped as in
# build; macOS releases come from `make release` (the app).
DIST_ARCHS ?= amd64 arm64
SHA256 = $(if $(shell command -v sha256sum),sha256sum,shasum -a 256)
.PHONY: dist
dist:
	rm -rf dist
	mkdir -p dist
	@set -e; for arch in $(DIST_ARCHS); do \
		name=sulky-$(VERSION)-linux-$$arch; \
		echo "  $$name.tar.gz"; \
		mkdir -p dist/$$name; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags "-X main.version=$(VERSION)" -o dist/$$name/sulky ./cmd/sulky; \
		cp LICENSE README.md docs/guide/linux.md dist/$$name/; \
		COPYFILE_DISABLE=1 tar --no-xattrs -C dist -czf dist/$$name.tar.gz $$name; \
		rm -rf dist/$$name; \
	done
	cd dist && $(SHA256) *.tar.gz > SHA256SUMS
	@cat dist/SHA256SUMS

test:
	go test ./...

vet:
	go vet ./...
	go vet -tags live ./internal/live

# Only the repository's own files (tracked or new, not ignored): `gofmt -l .`
# would also walk agent worktrees and build output.
# Files deleted but not yet staged are skipped.
fmt:
	@files=$$(git ls-files -co --exclude-standard '*.go') || exit 1; \
	files=$$(for f in $$files; do [ -e "$$f" ] && echo "$$f"; done); \
	out=; [ -z "$$files" ] || out=$$(gofmt -l $$files) || exit 1; \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

# staticcheck and govulncheck are pinned as tools in go.mod.
lint:
	go tool staticcheck ./...
	go tool staticcheck -tags live ./internal/live

# Known vulnerabilities in the code paths sulky uses (needs network).
vuln:
	go tool govulncheck ./...

# The tests skip go test's own vet: go vet ran just before.
check: fmt vet lint
	go test -vet=off ./...
	@$(MAKE) --no-print-directory app-design-check

# The daemon tests run sulky as a subprocess; SULKY_RACE builds that binary
# with -race too, and the tests fail on any report from the daemon or shims.
race:
	SULKY_RACE=1 go test -race ./internal/tui ./internal/terminal ./internal/daemon ./internal/shim ./internal/bus ./internal/acp ./internal/api

# Coverage of the tests themselves plus of the sulky processes they start
# (SULKY_COVER). Result: .cover/cover.out.
cover:
	rm -rf .cover
	mkdir -p .cover/unit .cover/proc
	SULKY_COVER=$(CURDIR)/.cover/proc go test -cover -coverpkg=./... ./... -args -test.gocoverdir=$(CURDIR)/.cover/unit
	go tool covdata percent -i=.cover/unit,.cover/proc
	go tool covdata textfmt -i=.cover/unit,.cover/proc -o .cover/cover.out
	@echo "HTML report: go tool cover -html=.cover/cover.out"

# Repeat the process-level tests to surface timing-dependent failures.
flaky:
	go test -count=5 -timeout 30m ./internal/daemon ./internal/tui ./internal/terminal ./internal/sshhelper

# The live tests (internal/live, docs/testing.md#live-tests): sulky against
# the real harnesses the person is logged in to, in place of the hand
# test's harness items. They spend the person's subscription (tiny prompts,
# small models, LIVE_MAX_USD caps a run at 0.50 by default), so neither
# check nor CI runs them. HARNESS=claude,opencode narrows the harnesses,
# RUN=<regexp> the tests.
# OpenCode runs on one of its free models unless LIVE_OPENCODE_MODEL names
# another (`opencode models` lists them).
HARNESS ?=
RUN ?= .
LIVE_OPENCODE_MODEL ?= opencode/deepseek-v4.1-flash-free
LIVE_CODEX_MODEL ?=
.PHONY: live
live:
	LIVE_HARNESS=$(HARNESS) LIVE_OPENCODE_MODEL=$(LIVE_OPENCODE_MODEL) LIVE_CODEX_MODEL=$(LIVE_CODEX_MODEL) go test -tags live -count=1 -timeout 60m -v -run '$(RUN)' ./internal/live

# The live tests that wait many minutes (LIVE_LONG=1; they cost wall time,
# not tokens): a planner's wait of 720 s on Claude, 330 s on Codex and 700 s
# on OpenCode, and a reclaim while the person's own agy has the conversation
# open. About 40 minutes for all four; HARNESS and RUN narrow them as for
# live. The tests that pick another OpenCode binary or start its service
# are opt-in by environment, not by target (docs/testing.md#live-tests):
# LIVE_OPENCODE_BIN=<opencode> and LIVE_OPENCODE_SERVICE=1.
RUN_LONG ?= LongWait|ReclaimWhileOpen
.PHONY: live-long
live-long:
	LIVE_LONG=1 LIVE_HARNESS=$(HARNESS) LIVE_OPENCODE_MODEL=$(LIVE_OPENCODE_MODEL) LIVE_CODEX_MODEL=$(LIVE_CODEX_MODEL) go test -tags live -count=1 -timeout 120m -v -run '$(RUN_LONG)' ./internal/live

# The hand test's Linux items against a real systemd user manager
# (packaging/linux/check.sh): a Debian container with systemd as PID 1,
# sulky from the `make dist` archive of this machine's architecture, a
# second build for the reinstall and the fake agent as harness. Needs
# Docker (Docker Desktop on macOS); the container is removed afterwards.
# LINUX_BASE picks the Debian under test: the default, trixie, has systemd
# 257; `make linux-systemd LINUX_BASE=debian:bookworm-slim` runs the same
# steps on systemd 252, where the key store is the file store.
LINUX_ARCH ?= $(shell go env GOARCH)
LINUX_BASE ?= debian:trixie-slim
LINUX_IMAGE = sulky-linux-check:$(subst /,-,$(subst :,-,$(LINUX_BASE)))
.PHONY: linux-systemd
linux-systemd:
	$(MAKE) --no-print-directory dist DIST_ARCHS=$(LINUX_ARCH)
	rm -rf .linux-check && mkdir -p .linux-check
	tar -xzf dist/sulky-$(VERSION)-linux-$(LINUX_ARCH).tar.gz -C .linux-check --strip-components=1
	CGO_ENABLED=0 GOOS=linux GOARCH=$(LINUX_ARCH) go build -ldflags "-X main.version=$(VERSION)-next" -o .linux-check/sulky-next ./cmd/sulky
	CGO_ENABLED=0 GOOS=linux GOARCH=$(LINUX_ARCH) go build -o .linux-check/fakeagent ./internal/acp/acptest/fakeagent
	cp packaging/linux/check.sh .linux-check/
	cp -R packaging/linux/hostsetup .linux-check/
	cp dist/sulky-$(VERSION)-linux-$(LINUX_ARCH).tar.gz dist/SHA256SUMS .linux-check/
	docker build -q -t $(LINUX_IMAGE) --build-arg BASE=$(LINUX_BASE) -f packaging/linux/systemd.Dockerfile packaging/linux
	@cid=$$(docker run -d --privileged --cgroupns=host -v /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /run/lock \
		-v $(CURDIR)/.linux-check:/check:ro $(LINUX_IMAGE)) || exit 1; \
	docker exec $$cid bash /check/check.sh; status=$$?; \
	docker rm -f $$cid >/dev/null; rm -rf .linux-check; exit $$status

# Fuzz every target for FUZZTIME (plain go test runs only their seeds).
FUZZTIME ?= 20s
FUZZ_TARGETS := ./internal/attention:FuzzFold ./internal/attention:FuzzMsgSummary ./internal/attention:FuzzOneLine ./internal/attention:FuzzCompoundNeverAllowed ./internal/attention:FuzzJSArgs \
	./internal/eventlog:FuzzReadFrom ./internal/forge:FuzzParseRemote \
	./internal/config:FuzzParse ./internal/config:FuzzEditText ./internal/acp:FuzzParse ./internal/workspace:FuzzGitParsers \
	./internal/store:FuzzSearchQuery ./internal/harness:FuzzParseCodexLimits
fuzz:
	@for t in $(FUZZ_TARGETS); do \
		pkg=$${t%%:*}; fn=$${t##*:}; echo "== $$fn ($$pkg)"; \
		go test $$pkg -run '^$$' -fuzz "^$$fn\$$" -fuzztime=$(FUZZTIME) || exit 1; \
	done

# The API contract for other languages: api/schema.json (JSON Schema) and
# api/swift/SulkyAPI.swift (Codable types), generated from internal/api.
# `make check` fails while they are out of date.
api:
	go test ./internal/api/contract -run '^TestGenerated$$' -update -count=1

# Every TUI screen rendered from staged data → .gallery/index.html (design
# reviews, before/after comparisons).
gallery:
	rm -rf .gallery
	SULKY_GALLERY=$(CURDIR)/.gallery go test ./internal/tui -run '^TestGallery$$' -count=1
	@echo "open .gallery/index.html"

# The app's design constants (colorsets, Tokens.swift, the mark's path)
# from macos/Design/tokens.json, a copy of the design system's tokens.
# `make check` fails while they are out of date.
app-design:
	python3 -I macos/Support/gen-design.py
app-design-check:
	python3 -I macos/Support/gen-design.py --check

# The app's unit tests (SulkyTests, hosted in a Debug build of the app,
# which stays off the daemon and the menu bar while it hosts them). The
# live tests (SulkyTests/Live) run the daemon, the fake agent and the fake
# GitHub from app-testbins (TEST_RUNNER_SULKY_TEST_BINS); without it they
# build the three with go once per test run. One test process at a time:
# two hosted apps would fight over the window server, so macos/Support/xcb.sh
# lets test runs wait for each other. xcb.sh also keeps the output short:
# errors, warnings, failed and slow tests, a summary; the full log is in
# macos/build/last-build.log, the result bundle in macos/build/last.xcresult.
# SUITE=<A,B> runs only those suites of SulkyTests (whole suites: selecting
# one Swift Testing function runs nothing). -skipPackagePluginValidation
# trusts SwiftTerm's build-info plugin, which xcodebuild otherwise refuses
# to run without a prompt.
APP_TESTBINS = $(APP_BUILD)/testbins
APP_XCODE = TEST_RUNNER_PATH="$$PATH" TEST_RUNNER_SULKY_TEST_BINS="$(CURDIR)/$(APP_TESTBINS)" \
	XCB_OUT=$(APP_BUILD) macos/Support/xcb.sh -project macos/Sulky.xcodeproj -scheme Sulky -configuration Debug \
	-derivedDataPath $(APP_BUILD)/DerivedData.noindex -clonedSourcePackagesDirPath "$(APP_PACKAGES)" \
	-skipPackagePluginValidation CODE_SIGN_IDENTITY=- -parallel-testing-enabled NO
APP_TEST = $(APP_XCODE) test
.PHONY: app-testbins
app-testbins:
	mkdir -p $(APP_TESTBINS)
	go build -o $(APP_TESTBINS)/sulky ./cmd/sulky
	go build -o $(APP_TESTBINS)/fakeagent ./internal/acp/acptest/fakeagent
	go build -o $(APP_TESTBINS)/fakegh ./internal/forge/forgetest/fakegh
app-test: app-testbins
	$(APP_TEST) $(if $(SUITE),$(foreach s,$(subst $(comma), ,$(SUITE)),-only-testing:SulkyTests/$(s)),-skip-testing:SulkyTests/GalleryTests -skip-testing:SulkyUITests)

# The UI tests (SulkyUITests, XCUITest): the app driven through its real
# windows against a throwaway daemon. Local only: the first run asks once
# to let the test runner control the computer (System Settings › Privacy
# & Security › Automation), which a hosted runner cannot grant.
# SUITE=<A,B> runs only those classes (or Class/testMethod) of SulkyUITests.
# Without SUITE the two cameras stay out (WindowTourUITests, HandLookUITests):
# they photograph rather than check and take many minutes; make vm-tour and
# SUITE=HandLookUITests run them.
UITEST_CAMERAS = WindowTourUITests HandLookUITests
.PHONY: app-uitest app-check
app-uitest: app-testbins
	$(APP_TEST) $(if $(SUITE),$(foreach s,$(subst $(comma), ,$(SUITE)),-only-testing:SulkyUITests/$(s)),-only-testing:SulkyUITests $(foreach s,$(UITEST_CAMERAS),-skip-testing:SulkyUITests/$(s)))

# Everything of the app that runs without a window: the design tokens,
# SulkyKit against a daemon, the app's unit and live tests.
app-check: app-design-check app-test app-l10n
	cd macos/SulkyKit && SULKY_TEST_BINS="$(CURDIR)/$(APP_TESTBINS)" swift test

# The same targets in a macOS VM (UTM), so the UI tests drive the VM's
# screen, not the person's: macos/Support/vm.sh copies the checkout in,
# runs the target there and brings the log and result bundle back to
# macos/build/vm/. The VM is named in ~/.config/sulky/vm.env;
# vm-provision runs once (it asks for the VM user's password).
.PHONY: vm-up vm-down vm-provision vm-uitest vm-tour vm-app-test vm-app-check
vm-up:
	macos/Support/vm.sh up
vm-down:
	macos/Support/vm.sh down
vm-provision:
	macos/Support/vm.sh provision
vm-uitest:
	macos/Support/vm.sh make app-uitest $(if $(SUITE),SUITE=$(SUITE))
# The window tour (macos/SulkyUITests/WindowTourUITests.swift): every
# window, sheet and popover photographed in the VM, the shots brought to
# .artifact/tour/<date>[-variant]/ with shrunk copies in small/.
# SECTION=<1-9|name> runs one section; TOUR_LANG=de, TOUR_APPEARANCE=dark|light
# and TOUR_WIDTH=900 vary the run.
vm-tour:
	macos/Support/vm.sh tour $(if $(SECTION),SECTION=$(SECTION)) $(if $(TOUR_LANG),TOUR_LANG=$(TOUR_LANG)) \
		$(if $(TOUR_APPEARANCE),TOUR_APPEARANCE=$(TOUR_APPEARANCE)) $(if $(TOUR_WIDTH),TOUR_WIDTH=$(TOUR_WIDTH))
vm-app-test:
	macos/Support/vm.sh make app-test $(if $(SUITE),SUITE=$(SUITE))
vm-app-check:
	macos/Support/vm.sh make app-check

# The app's pure logic (parsers, rules; no SwiftUI, no localized text) lives
# in SulkyKit's Core/ and is tested here in seconds, without a hosted app or
# a daemon.
.PHONY: app-unit
app-unit:
	cd macos/SulkyKit && swift test --filter SulkyCoreTests

# The string catalog against what the compiler extracted in the last Debug
# build: every string present and translated to German. xcodebuild on the
# command line does not sync Localizable.xcstrings; `l10n.py missing` lists
# what to add, `l10n.py add <file.json>` adds it.
# The projects the app ships that others wrote, with their licenses, for
# sulky › About sulky › Acknowledgements: macos/Sulky/Resources/
# Acknowledgements.json from the Swift packages the app links (checkouts in
# APP_PACKAGES, fetched by `make app`) and the Go modules of the helper.
# Run it after a dependency changes; `make release` refuses a stale file.
.PHONY: acknowledgements
acknowledgements:
	APP_PACKAGES="$(APP_PACKAGES)" python3 -I macos/Support/acknowledgements.py write

.PHONY: app-l10n
app-l10n:
	python3 -I macos/Support/l10n.py check

# Every app scene rendered off screen in Light, Dark and both with Increase
# Contrast, in English and German, beside its board or component preview
# from the design system → .app-gallery/index.html. The references come
# from the local copies in .artifact/ and headless Chrome. ONLY=<ids> limits
# it (comma-separated scene ids, e.g. ONLY=InboxRow,201-inbox). Built once,
# run once per language.
app-gallery:
	rm -rf .app-gallery
	$(APP_XCODE) build-for-testing
	TEST_RUNNER_SULKY_GALLERY=$(CURDIR)/.app-gallery TEST_RUNNER_SULKY_GALLERY_ONLY=$(ONLY) \
		$(APP_XCODE) test-without-building -only-testing:SulkyTests/GalleryTests -testLanguage en -testRegion US
	TEST_RUNNER_SULKY_GALLERY=$(CURDIR)/.app-gallery TEST_RUNNER_SULKY_GALLERY_ONLY=$(ONLY) \
		$(APP_XCODE) test-without-building -only-testing:SulkyTests/GalleryTests -testLanguage de -testRegion DE
	python3 -I macos/Support/gallery.py .app-gallery $(subst $(comma), ,$(ONLY))
	@echo "open .app-gallery/index.html"

comma := ,

# The macOS app (development build: bundle id io.sulky.dev). The Go helper
# is built for arm64 without cgo (modernc sqlite is pure Go) and signed
# first; xcodebuild copies it to Contents/Helpers with Code Sign On Copy
# (never codesign --deep) and the launch agent plist to
# Contents/Library/LaunchAgents. Result: macos/build/sulky.app.
#
# Signed with the keychain's "Apple Development" identity if there is one,
# else ad hoc. SMAppService pins the daemon to its signature (a launch
# constraint): with a team that is team and identifier, which survive a
# rebuild; ad hoc it is the hash, so after each rebuild launchd refuses the
# new helper until sulky is turned off and on under Login Items. Choose
# another identity with `make app SIGN_IDENTITY="…"`. Xcode's derived data
# goes to DerivedData.noindex: Spotlight and Launchpad skip it, so its
# intermediate copy does not show up as a second sulky.app.
.PHONY: app
APP_BUILD ?= macos/build
# Swift packages (Sparkle, SwiftTerm) are fetched once into a cache shared
# by every checkout and worktree, not again under each APP_BUILD.
APP_PACKAGES ?= $(HOME)/Library/Caches/sulky/SourcePackages
SIGN_IDENTITY ?= $(or $(shell security find-identity -v -p codesigning 2>/dev/null | sed -n 's/.*"\(Apple Development: [^"]*\)".*/\1/p' | head -1),-)
# Ad hoc there is no team, and under the Hardened Runtime dyld's library
# validation then refuses the embedded Sparkle.framework at launch ("different
# Team IDs"): an ad hoc build runs without the Hardened Runtime.
APP_RUNTIME = $(if $(filter -,$(SIGN_IDENTITY)),ENABLE_HARDENED_RUNTIME=NO,OTHER_CODE_SIGN_FLAGS=--options=runtime)
# The identity's team (its certificate's OU). A command-line identity signs
# every target, SwiftTerm's build-plugin tools too, and those fail without a
# team ("Signing for SwiftTermBuildInfoPlugin requires a development team")
# and with automatic signing, which an explicit identity contradicts. The
# app's own targets sign manually already.
SIGN_TEAM ?= $(if $(filter -,$(SIGN_IDENTITY)),,$(shell security find-certificate -c "$(SIGN_IDENTITY)" -p 2>/dev/null | openssl x509 -noout -subject 2>/dev/null | sed -n 's/.*OU *= *\([A-Z0-9]*\).*/\1/p'))
# CFBundleShortVersionString must be numeric: the last tag (v1.2.0-3-g… →
# 1.2.0), else 0.0.0, so a build before the first tag never looks like a
# release. CFBundleVersion is the commit count: an integer that rises with
# every commit; the exact commit is in SulkyVersion (SULKY_VERSION).
APP_VERSION = $(or $(shell echo '$(VERSION)' | sed -n 's/^v\{0,1\}\([0-9][0-9]*\.[0-9][0-9.]*\).*/\1/p'),0.0.0)
APP_BUILD_NUMBER = $(or $(shell git rev-list --count HEAD 2>/dev/null),1)
app:
	mkdir -p $(APP_BUILD)/helper
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags "-X main.version=$(VERSION)" -o $(APP_BUILD)/helper/sulky ./cmd/sulky
	codesign -s "$(SIGN_IDENTITY)" -i io.sulky.cli $(if $(filter -,$(SIGN_IDENTITY)),,-o runtime) -f $(APP_BUILD)/helper/sulky
	XCB_OUT=$(APP_BUILD) macos/Support/xcb.sh -project macos/Sulky.xcodeproj -scheme Sulky -configuration Release \
		-derivedDataPath $(APP_BUILD)/DerivedData.noindex -clonedSourcePackagesDirPath "$(APP_PACKAGES)" \
		-skipPackagePluginValidation CODE_SIGN_IDENTITY="$(SIGN_IDENTITY)" $(if $(SIGN_TEAM),DEVELOPMENT_TEAM=$(SIGN_TEAM) CODE_SIGN_STYLE=Manual) $(APP_RUNTIME) SULKY_HELPER_PREBUILT=YES \
		MARKETING_VERSION=$(APP_VERSION) CURRENT_PROJECT_VERSION=$(APP_BUILD_NUMBER) SULKY_VERSION=$(VERSION) build
	rm -rf $(APP_BUILD)/sulky.app
	ditto $(APP_BUILD)/DerivedData.noindex/Build/Products/Release/sulky.app $(APP_BUILD)/sulky.app
	macos/Support/strip-sparkle-xpc.sh $(APP_BUILD)/sulky.app "$(SIGN_IDENTITY)"
	codesign --verify --strict --verbose=2 $(APP_BUILD)/sulky.app

# A release of the app (M7 phase 8): bundle id io.sulky, signed with the
# Developer ID under the Hardened Runtime, notarized and stapled, as a DMG
# and the zip Sparkle updates from → macos/build/release/<version>/.
# Publishes nothing. Needs SULKY_SPARKLE_PUBLIC_KEY (docs/development.md › Releasing);
# see macos/Support/release.sh for the other settings.
#   make release VERSION=0.3.0
.PHONY: release
release:
	macos/Support/release.sh "$(VERSION)"
