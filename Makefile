# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors

.PHONY: check-headers

check-headers:
	bash scripts/tests/check-license-headers.test.sh
	bash scripts/check-license-headers.sh .

.PHONY: server-generate server-test server-test-live server-build server-lint server-check-generated server-license-check

server-generate server-test server-test-live server-build server-lint server-check-generated server-license-check: server-%:
	$(MAKE) -C server $*

.PHONY: eval

eval: ; $(MAKE) -C server eval

COMPOSE := docker compose -f infra/compose/docker-compose.yml
COMPOSE_FAKEAI := $(COMPOSE) -f infra/compose/docker-compose.fakeai.yml

.PHONY: compose-config dev-up dev-up-fakeai dev-down smoke smoke-prod

compose-config:
	$(COMPOSE) --env-file infra/compose/.env.example config -q
	$(COMPOSE_FAKEAI) --env-file infra/compose/.env.example config -q
	SFM_VERSION=0.0.0 docker compose -f infra/compose/prod/docker-compose.yml \
		--env-file infra/compose/prod/.env.example --profile '*' config -q

dev-up:
	@bash infra/scripts/dev-env.sh infra/compose/.env.example infra/compose/.env
	$(COMPOSE) --env-file infra/compose/.env up -d --build --wait

# The development stack with every AI role on the fake provider; never with real files.
dev-up-fakeai:
	@bash infra/scripts/dev-env.sh infra/compose/.env.example infra/compose/.env
	$(COMPOSE_FAKEAI) --env-file infra/compose/.env up -d --build --wait

dev-down:
	$(COMPOSE_FAKEAI) --env-file infra/compose/.env down --remove-orphans

smoke:
	bash infra/scripts/smoke.sh

smoke-prod:
	bash infra/scripts/smoke-prod.sh

INFRA_TESTS := $(filter-out infra/scripts/tests/caddy.test.sh, \
  $(wildcard infra/scripts/tests/*.test.sh))

.PHONY: infra-test caddy-test shellcheck actionlint ci

infra-test:
	@for t in $(INFRA_TESTS); do echo "== $$t"; bash $$t || exit 1; done

caddy-test:
	bash infra/scripts/tests/caddy.test.sh

shellcheck:
	$(SHELLCHECK) scripts/*.sh scripts/tests/*.sh infra/scripts/*.sh apps/tool/*.sh \
	  apps/tool/tests/*.sh apps/ios/ios/tool/*.sh apps/macos/macos/tool/*.sh \
	  infra/scripts/tests/*.sh infra/scripts/tests/stubs/docker

actionlint:
	go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12 .github/workflows/*.yml

ci: check-headers server-check-generated server-lint server-license-check server-test \
  compose-config models-compose-config models-test actionlint apps-bootstrap apps-check-generated \
  apps-analyze apps-test apps-build-android apps-platform-test apps-tool-test apps-license-check \
  apps-native-test infra-test caddy-test smoke

# Local AI kit (infra/models)
SHELLCHECK ?= shellcheck
MODELS_SCRIPTS := infra/models/sfm-models infra/models/scripts/*.sh infra/models/tests/*.sh

.PHONY: models-test models-compose-config models-shellcheck

models-test:
	bash infra/models/tests/run.sh

models-compose-config:
	bash infra/models/scripts/validate-recipes.sh

# Errors and warnings only: the test stubs keep bash code in single quotes on purpose (SC2016, info).
models-shellcheck:
	$(SHELLCHECK) -S warning -x $(MODELS_SCRIPTS)

# Flutter apps (apps/)
FLUTTER ?= flutter
APPS_SHARED := shared/sfm_api shared/sfm_core shared/sfm_ui shared/sfm_app
APPS_FLUTTER := shared/sfm_core shared/sfm_ui shared/sfm_app android
APPS_FORMAT := $(APPS_SHARED) shared/sfm_platform \
  $(foreach p,android ios macos windows linux,$(p)/lib $(p)/test $(p)/integration_test $(p)/test_driver)
ANDROID_DEVICE ?= emulator-5554

.PHONY: apps-bootstrap apps-analyze apps-test apps-generate apps-check-generated
.PHONY: apps-build-android apps-integration-android apps-reference-images

apps-reference-images:
	cd apps/shared/sfm_ui && $(FLUTTER) test --tags reference --update-goldens
	cd apps/shared/sfm_app && $(FLUTTER) test --tags reference --update-goldens

apps-build-android:
	cd apps/android && $(FLUTTER) build apk --release

apps-integration-android:
	cd apps/android && $(FLUTTER) test integration_test/app_flow_test.dart integration_test/ai_flow_test.dart -d $(ANDROID_DEVICE)

apps-bootstrap:
	bash apps/tool/tests/check-flutter-version.test.sh
	bash apps/tool/check-flutter-version.sh apps/.fvmrc
	cd apps && $(FLUTTER) pub get

apps-analyze:
	cd apps && dart format --output=none --set-exit-if-changed $(APPS_FORMAT)
	cd apps && $(FLUTTER) analyze

apps-test:
	@if [ -d apps/shared/sfm_api/test ]; then cd apps/shared/sfm_api && dart test; fi
	@for d in $(APPS_FLUTTER); do \
	  [ -d apps/$$d/test ] || continue; \
	  echo "== apps/$$d"; (cd apps/$$d && $(FLUTTER) test --exclude-tags reference) || exit 1; \
	done

apps-generate:
	bash apps/tool/openapi-generate.sh
	cd apps/shared/sfm_core && dart run build_runner build
	cd apps/shared/sfm_app && $(FLUTTER) gen-l10n
	cd apps/shared/sfm_platform && $(FLUTTER) gen-l10n
	find apps/shared \( -name '*.g.dart' -o -path '*/lib/src/generated/*.dart' -o -path '*/lib/src/l10n/*.dart' \) \
	  -exec dart format {} + >/dev/null

# The platform projects of P10 and their shared package; later tasks add each project.
APPS_P10 := shared/sfm_platform android ios macos windows linux

.PHONY: apps-platform-test apps-license-check

apps-platform-test:
	@for d in $(APPS_P10); do echo "== apps/$$d"; (cd apps/$$d && $(FLUTTER) test) || exit 1; done

apps-license-check:
	bash apps/tool/tests/check-pub-licenses.test.sh
	bash apps/tool/check-pub-licenses.sh apps/pubspec.lock apps/tool/license-overrides.txt

# Leaves the photo library code of background_downloader out of the iOS build.
IOS_BUILD_ENV := BYPASS_PERMISSION_IOSADDTOPHOTOLIBRARY=1 BYPASS_PERMISSION_IOSCHANGEPHOTOLIBRARY=1

.PHONY: apps-build-ios apps-native-test

apps-build-ios:
	cd apps/ios && $(IOS_BUILD_ENV) $(FLUTTER) build ios --release --no-codesign

apps-native-test:
	bash apps/tool/native-tests.sh

.PHONY: apps-build-macos

apps-build-macos:
	cd apps/macos && $(FLUTTER) build macos --release

.PHONY: apps-build-windows

apps-build-windows:
	cd apps/windows && $(FLUTTER) build windows --release

.PHONY: apps-build-linux

apps-build-linux:
	cd apps/linux && $(FLUTTER) build linux --release

.PHONY: apps-tool-test

apps-tool-test:
	@for t in apps/tool/tests/*.test.sh; do echo "== $$t"; bash "$$t" || exit 1; done

.PHONY: apps-smoke

apps-smoke:
	bash apps/tool/launch-smoke.sh $(PLATFORM)

apps-check-generated: apps-generate
	@git diff --quiet -- apps api && test -z "$$(git ls-files --others --exclude-standard -- apps api)" || { \
	  git status --short -- apps api; \
	  echo "generated code is out of date: run 'make apps-generate' and commit"; exit 1; }
