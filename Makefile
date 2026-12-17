# Orb — AstraFoundry's full-duplex voice super agent for the Mac.
DESKTOP := apps/desktop
CORE    := packages/core
ORBD    := apps/orbd
QTA     := qta
SNAP    ?= $(CURDIR)/.workspace/snap
VERSION := $(shell sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' $(DESKTOP)/mygo.json | head -n 1)

.PHONY: help run preview fresh build app check test vet snapshots icon models asr-runtime clean reset reset-data reset-models reset-secrets reset-all

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-14s %s\n", $$1, $$2}'

run: ## Run Orb from source with the real core
	cd $(DESKTOP) && go run .

preview: ## Run the interface on the scripted preview Orb
	cd $(DESKTOP) && ORB_PREVIEW=1 go run .

fresh: ## Run the preview from first-run onboarding
	cd $(DESKTOP) && ORB_PREVIEW=1 ORB_FRESH=1 go run .

app: orbd auv ## Build and open the development .app (needed for microphone permission)
	cd $(DESKTOP) && CGO_ENABLED=1 go tool mygo dev

build: orbd auv ## Build the production .app and .dmg with orbd inside
	cd $(DESKTOP) && CGO_ENABLED=1 go tool mygo build -platform darwin/arm64

vet: ## Vet all modules
	cd $(CORE) && go vet ./...
	cd $(ORBD) && go vet ./...
	cd $(DESKTOP) && go vet ./...
	cd $(QTA) && go vet -tags orbqta ./...

test: ## Unit and headless UI tests
	cd $(CORE) && go test ./...
	cd $(ORBD) && go test ./...
	cd $(DESKTOP) && go test ./...
	cd $(QTA) && go test -tags orbqta ./...

.PHONY: auv orbd stop-orbd
auv: ## Stage the pinned computer driver and license
	sh scripts/stage-auv.sh

orbd: ## Build the always-on runtime into the app's resources
	mkdir -p $(DESKTOP)/resources/darwin-arm64
	cd $(ORBD) && CGO_ENABLED=1 go build -ldflags "-X main.buildVersion=$(VERSION)" -o ../desktop/resources/darwin-arm64/orbd .

stop-orbd: ## Stop the current orbd without resetting data (quit Orb first to keep it stopped)
	bash scripts/stop-orbd.sh

check: vet test ## Vet and test everything

snapshots: ## Render every screen to .workspace/snap
	mkdir -p $(SNAP)
	cd $(DESKTOP) && ORB_SNAPSHOT=$(SNAP) go test ./ui/... -run 'Snapshot|Flow' -count=1

icon: ## Render the app icon (ceramic Orb, orbit trace, two moons)
	uv run --quiet --with numpy --with pillow --with scipy python scripts/icon/render_icon.py $(DESKTOP)/resources/icon.png

models: ## Install Silero and Kokoro (not the Qwen speech model)
	./scripts/models.sh

asr-runtime: ## Stage speech.cpp (needs network, cmake, and the macOS SDK)
	./scripts/stage-asr-runtime.sh

reset: ## Reset settings and onboarding; keep conversations, memory, plugins, models
	./scripts/reset.sh config

reset-data: ## Reset all Orb data except speech models (asks first; YES=1 skips)
	./scripts/reset.sh data

reset-models: ## Remove Orb's downloaded speech models; Arion's stay (asks first)
	./scripts/reset.sh models

reset-secrets: ## Remove Orb's API keys and connector secrets from Keychain (asks first)
	./scripts/reset.sh secrets

reset-all: ## Reset everything: data, models and Keychain items (asks first)
	./scripts/reset.sh all

clean: ## Remove build output
	rm -rf $(DESKTOP)/build $(DESKTOP)/.mygo

.PHONY: research-skills
research-skills: ## Install or verify the pinned organization research skills locally
	@test -n "$(SKILLS_ROOT)" || { echo 'Set SKILLS_ROOT to a trusted AstraFoundry/skills checkout.' >&2; exit 1; }
	python3 "$(SKILLS_ROOT)/scripts/install_research.py" --target . --revision "$$(cat research-skills.rev)"
