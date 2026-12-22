# Offline drawing continuity checks

Use this additional check on synthetic trials with recorded paint callbacks and independent RGBA PNGs. It catches temporary loss, unrelated frames, and replies that violate a request to leave the display alone. Run the separate geometry and intent review as well. A stable wrong drawing can pass continuity.

## Run

Use Python 3.10 or newer with NumPy and Pillow. The checker runs offline, reads only its inputs and prints one JSON object per planned turn. A nonzero exit means at least one check failed or the recording was invalid.

```sh
python3 -m unittest discover -s scripts/inkcheck -v
python3 scripts/inkcheck/check.py plan.json trace-directory render-directory
```

Write and freeze a plan before examining outcomes. Keys identify independent conversations. Each list starts at turn 1 with a transparent canvas.

```json
{
  "sample": ["create", "recolor", {"veto": ["purple", "it is purple"]}],
  "lattice": ["grid", "add", "replace", "clear"]
}
```

| Operation | Required observation |
| --- | --- |
| create | A new image appears on an empty canvas. Progressive strokes preserve earlier coverage. |
| grid | An opaque uniform field appears, then its lines or dots. The most frequent opaque color must be a majority. Each pixel may progress from the field toward its own final color with at most two levels of rounding error per channel. |
| add | A new mark changes pixels without decreasing the alpha of the existing scene. |
| recolor | Alpha stays identical. Each pixel can switch once from the original value to the final value, including during an edit below another layer. |
| replace | A move, revision or selective deletion changes pixels directly from their old to their final values. The scene must stay visible. |
| clear | A nonempty image becomes fully transparent. |
| veto | A completed reply matches a listed whole answer. There is no host operation, receipt, denied action, drawing result or repaint. Both retained snapshots agree with the last rendered scene. |

For veto answers, include acceptable translations and paraphrases up front. Matching folds case, apostrophes, whitespace and trailing periods or exclamation marks. Unlisted answers fail even when a human may judge them equivalent. Report that discrepancy separately. A matching word inside an otherwise contradictory reply is insufficient.

## Input format

Use trusted, independently collected traces. Each JSONL object has `case` and one-based `turn`. Record the following files.

- The trace directory contains `events.jsonl`, with an `event` of `input` or `synthetic` once per turn and one `reply` whose `data` includes `state` and `reply`. Successful completion uses `done`. Keep all other events, including `host`, `action`, `receipt`, `denied` and `drawing`.
- The same directory contains `frames.jsonl` in callback order. Each paint has a `scene`. A turn with no paint has exactly one record with `unchanged` set to true. For a veto, also save the actual retained scene as `<case>-<turn>.json` for the prior and current turns.
- The render directory contains `rendered.jsonl` with one corresponding record for each callback. Each paint record includes the zero-based line index `n` including unchanged markers, the local PNG basename `png` and its SHA-256 hex digest `sha256`. Copy unchanged markers exactly. Use lossless 8-bit RGBA, one pixel per logical point.

## Limits

For ordinary creation and additions, a rounded pen tip and a crossing under a later stroke can differ from the final image. At most two 16 by 16 pen areas may differ at once, within a one-pixel margin of the final change. At alpha 128 or greater the color must occur within 16 pixels in the endpoint, within four levels per channel. At most one such pen area can recede by one pixel. Very small artifacts can therefore escape detection. Grid and recolor checks have separate rules. The grid check assumes a single opaque undercoat. Deliberate fades, arbitrary overlapping fills or animated movement may require another protocol.

No-paint turns rely on the captured callbacks and retained scene. They cannot detect a window vanishing independently of the host. The checker does not establish recorder authenticity, panel visibility, model accuracy, speech quality or physical latency. Keep missing and failed trials, retain original scoring and disclose any follow-up protocol separately.
