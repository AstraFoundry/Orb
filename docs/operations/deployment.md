# Deployment

Orb Phase 1 is packaged as a macOS `.app` bundle and `.dmg` using MyGo.

## Bundle configuration (`apps/desktop/mygo.json`)

`apps/desktop/mygo.json` defines the macOS application bundle:

- **Name / slug:** `Orb` / `orb`
- **Bundle identifier:** `si.astrafoundry.orb`
- **Version:** `0.1.0`
- **Output directory:** `apps/desktop/build/`
- **Minimum macOS version:** `14.0`
- **Info.plist entries:**
  - `NSMicrophoneUsageDescription` — explains on-device speech recognition for macOS microphone TCC.
  - `LSApplicationCategoryType` — `public.app-category.developer-tools`.
  - `CFBundleDevelopmentRegion` — `en`, with localizations `["en", "zh-Hans"]`.

App icon source: `apps/desktop/resources/icon.png` (generated from the Orb shader via `make icon`).

## Building the release bundle

```sh
make build
```

Runs `cd apps/desktop && go tool mygo build`, producing `Orb.app` and a `.dmg` under `apps/desktop/build/`.

Clean build artifacts with:

```sh
make clean
```

## Code signing and notarization (planned)

Developer ID signing, hardened runtime entitlements, and Apple notarization are planned for a later milestone before public distribution. Phase 1 builds are unsigned local bundles.
