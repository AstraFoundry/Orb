# Segments

Unlike TypeScript FSD repositories that split every slice into `ui/`, `model/`, `api/`, and `lib/` subdirectories, Orb's Go slices are small single-package directories. Keeping a slice in one Go package avoids artificial sub-packages while preserving the same separation of concerns by file and symbol.

## Typical file structure inside a Go slice

- `<slice>.go` — exported `State`, `Props`, and `Render` (or `New` / `View` for stateful roots such as `ui/app` and `ui/pages/onboarding`), plus unexported rendering helpers.
- Additional focused files when a slice has distinct concerns:
  - `ui/widgets/orb/shader.go` — GPU shader uniforms and draw setup, separate from `orb.go` layout and hit testing.
  - `ui/shared/kit/markdown.go` — Markdown renderer, separate from `kit.go` primitives.
  - `ui/shared/copy/messages.go` — message keys and `en`/`zh-Hans` maps, separate from `copy.go` lookup logic.
- `<slice>_test.go` — headless `ui.Tester` and snapshot tests in the same package (`app_test.go`, `onboarding_test.go`, `orb_test.go`, `icon_test.go`).

## Keeping state separate from rendering

- Views are immediate-mode functions (`Render(c *ui.Context, t theme.Tokens, ...)`).
- Persistent UI-local state (scroll state, text drafts, expanded rows, dialog open flags) lives in an exported `State` struct owned by the parent (`ui/app.App` or a page's `State`), or in `ui.Local` for animation-only state (such as `figureState` in `widgets/orb`).
- Domain data and mutations always live behind `runtime.Store` and `application.Orb`, never inside widget state.
