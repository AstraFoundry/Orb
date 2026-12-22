# Optional whole-frame revision check

Use the [offline input format](README.md) and a plan fixed before reviewing results. Run this additional check for edits that should appear in one step. It uses the original checker unchanged.

```sh
python3 scripts/inkcheck/atomic.py plan.json trace-directory render-directory
python3 -m unittest discover -s scripts/inkcheck -v
```

Each JSON line preserves the original `passed`, `reason` and paint count. `atomic_checked` indicates that the additional check ran. `atomic_reason` reports only a new failure. `strict_passed` requires the original result and any applicable extra check to pass. Original failures, grids and vetoes retain their original scores and skip the extra stage. The process exits nonzero on any failure or invalid input.

- During `recolor`, `replace` and `clear`, every callback must match the complete old or final RGBA image. After the final image first appears, every subsequent frame must match it. A checkerboard of old and new colors, a temporary duplicate and a missing object all fail when their images differ from both endpoints.
- For progressive `create` and `add`, track the largest absolute change from the original canvas across premultiplied red, green, blue and alpha. On an empty canvas this equals alpha. Once the peak change at a pixel reaches 32 of 255, that pixel or one of its eight neighbors must retain at least half that peak in each later frame. The neighborhood allows a one-pixel shift of a rounded tip. Tracking the peak catches gradual disappearance as well as sudden loss.

## Interpretation

The extra check rejects deliberate wipes, dissolves and animated moves. It may reject a valid overpaint that approaches the original substrate color. Shifts within one pixel, faint strokes, unresolved changes inside a dense texture and changes in hue at similar contrast can escape the visibility check. Neither checker establishes stroke order during progressive reveal. A grid could reveal disconnected segments in arbitrary order. Only recorded callbacks are observable, so a successful single-paint edit provides no evidence about display compositor timing.

Review endpoints independently for intended geometry, color, contrast, object counts and valid answers. An edit that erases part of an existing mark instead of adding a new one may still change the image in a single step and pass continuity. Keep scores and failures from the original and strict protocols separately.
