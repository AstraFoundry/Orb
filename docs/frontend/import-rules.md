# Import rules

Imports in `apps/desktop/ui` follow a strict top-down hierarchy.

## Allowed layer imports

```text
app       -> pages, widgets, features, entities, shared
pages     -> widgets, features, entities, shared
widgets   -> features, entities, shared
features  -> entities, shared
entities  -> shared
shared    -> shared (acyclic), external UI libraries
```

## Rules

1. **Downward only.** A lower layer never imports a higher layer. For example, `widgets` never imports `pages`, and `features` never imports `widgets`.
2. **No cross-slice imports within a layer.** Two packages in the same layer (`widgets/*`, `features/*`, `entities/*`, `pages/*`) do not import each other. Push shared logic to a lower layer or pass callbacks through `Props`.
3. **Never import `apps/desktop/infrastructure/*` or `apps/desktop/bootstrap` from `apps/desktop/ui/*`.** The UI talks to the core exclusively through `ui/shared/runtime.Store` and `orb.local/core/{domain,application}`.
4. **Never import `apps/desktop/ui/shared/runtime/preview` from production UI views.** `preview` is imported only by `apps/desktop/bootstrap` (when `ORB_PREVIEW=1` or core fallback is active) and by `*_test.go` files.
5. **External UI dependencies:**
   - `github.com/egoist/mygo/ui` (and `ui/shader` in `widgets/orb`) for native layout, drawing, and shaders.
   - `github.com/AstraFoundry/design/packages/mygo/sunbeam` for Sunbeam palette, theme, and stock controls (`Button`, `PrimaryButton`, `GhostButton`, `Switch`, `Checkbox`, `Select`, `Dialog`, `Panel`, `Field`, `Badge`, `Spinner`, `Segmented`, `Toasts`, `Scheme`).
   - `github.com/egoist/mygo` is imported only by `ui/shared/runtime` (for `mygo.RunOnMain`) and `apps/desktop/bootstrap`.
