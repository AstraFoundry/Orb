# Orb — AstraFoundry's full-duplex voice super agent for the Mac.
DESKTOP := apps/desktop
CORE    := packages/core
SNAP    ?= $(CURDIR)/.workspace/snap

.PHONY: help run preview fresh build app check test vet snapshots icon models clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-11s %s\n", $$1, $$2}'

run: ## Run Orb from source with the real core
	cd $(DESKTOP) && go run .

preview: ## Run the interface on the scripted preview Orb
	cd $(DESKTOP) && ORB_PREVIEW=1 go run .

fresh: ## Run the preview from first-run onboarding
	cd $(DESKTOP) && ORB_PREVIEW=1 ORB_FRESH=1 go run .

app: ## Build and open the development .app (needed for microphone permission)
	cd $(DESKTOP) && CGO_ENABLED=1 go tool mygo dev

build: ## Build the production .app and .dmg
	cd $(DESKTOP) && CGO_ENABLED=1 go tool mygo build -skip-dmg -platform darwin/arm64

vet: ## Vet both modules
	cd $(CORE) && go vet ./...
	cd $(DESKTOP) && go vet ./...

test: ## Unit and headless UI tests
	cd $(CORE) && go test ./...
	cd $(DESKTOP) && go test ./...

check: vet test ## Vet and test everything

snapshots: ## Render every screen to .workspace/snap
	mkdir -p $(SNAP)
	cd $(DESKTOP) && ORB_SNAPSHOT=$(SNAP) go test ./ui/... -run 'Snapshot|Flow' -count=1

icon: ## Render the app icon (ceramic Orb, orbit trace, two moons)
	uv run --quiet --with numpy --with pillow --with scipy python scripts/icon/render_icon.py $(DESKTOP)/resources/icon.png

models: ## Install the on-device speech models
	./scripts/models.sh

clean: ## Remove build output
	rm -rf $(DESKTOP)/build $(DESKTOP)/.mygo
