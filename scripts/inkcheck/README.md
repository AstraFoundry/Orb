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

## Final-frame visibility and installed trials

Run the following on macOS with Xcode command line tools, Pillow and NumPy. Use a new image directory on each run. Process each scenario's complete directory in one invocation. The script visits zero-padded turn filenames in order and keeps prior measurements separate by directory. Use absolute paths to the trial directories.

```sh
python3 scripts/inkcheck/visibility.py "$PWD/attempt" --images png > pixels.jsonl
python3 scripts/inkcheck/trial_report.py plan.json > inventory.jsonl
python3 scripts/inkcheck/trial_report.py --legacy plan.json > original-inventory.jsonl
```

Both versions use the production AppKit view offscreen on a 600 by 400 point canvas. They compare the full bitmap against a replay with one contour omitted, retaining peak channel difference and changed pixel count. A contour starts at a stroke start or pen lift. Layer and point indexes are zero-based. One logical member can have multiple contours. Empty scenes fail this gate. Use a separate check for tasks that clear a scene.

The original v1 gate requires every contour to change some channel by more than two levels. Pass `--legacy` to `visibility.py` for the original raw measurement. Pass `--legacy` to `trial_report.py` with either raw format to reproduce the original inventory and exit code.

V2 uses the same threshold. For a contour with no measurable contribution, it renders that contour alone and again above its original underlay with all later contours removed. A visible isolated contour that measurably changes the underlay is recorded as covered. A blank contour, an indistinguishable mark on matching paint, or a scene with no contributing contour fails. A frame can have raw status `occluded` only if all non-contributing contours have evidence of coverage. The raw measurement alone cannot establish whether the coverage was intended.

Use an explicit plan for every attempt, including aborted attempts. The following example schedules a covered contour in the second turn and its reveal in the third. Use the actual signed daemon digest. A trial folder contains one subdirectory per scenario with the scenario name, a hyphen and a random suffix. Resolve plan paths relative to the plan directory. Use absolute paths in the pixel inventory and the blind key.

```json
{
  "attempts": [{
    "name": "first",
    "folder": "attempt",
    "sha256": "replace-with-daemon-sha256",
    "model": "model-id",
    "cases": {
      "sample": {
        "turns": 3, "speech": true,
        "visibility": {
          "1": {"components": 1, "occluded": 0},
          "2": {"components": 2, "occluded": 1},
          "3": {"components": 1, "reveal_from": 2}
        }
      }
    }
  }],
  "pixels": ["pixels.jsonl"],
  "reviews": [{"key": "key.json", "grades": ["review.tsv"]}]
}
```

Freeze the optional `visibility` schedule independently of model responses. Rules are keyed by one-based turn number. The optional `components` property requires an exact contour count. Set it only when projection count is part of the contract. The `occluded` count specifies how many contours must be fully covered. Zero requires all contours to contribute. Unscheduled coverage is `uncertain` and cannot pass. Missing, empty and invisible scenes never become valid because coverage was requested.

Replay each build with its own native renderer. An adaptive contrast edge may give a line a measurable contribution over matching paint. A later opaque cover can still hide it. Preserve both controls, and compare the same recorded paths across renderer revisions separately from live trials. Neither an edge nor an antialiasing difference proves the intended fill, identity or count.

Use `reveal_from` to require every covered contour from an earlier verified turn to reappear, including duplicates. Use the turn after the last intended edit to the hidden appearance, before the cover moves. For each restored contour, the probe records a fingerprint of the changed pixel positions and their resulting RGBA bytes against its underlay. Later, matched native difference counts and peaks select possible candidates. A successful reveal requires identical fingerprints against the measured scene with the candidate omitted. An unchanged count alone cannot pass. This exact check requires the same footprint and appearance against the same underlay. A moved or recolored reveal needs an independent expectation. A reveal processed without its earlier turn cannot be certified. V2 exposes `visual_check`, `visual_reason` and `legacy_pixels` separately. Compare both builds under both gates and keep raw measurements, errors and disagreements.

The private key maps random labels such as `Q01` to absolute scenario directories. Give reviewers the recognized requests, observed frames and responses without the key, version, expected effects or scores. Keep structured rejection evidence available for a separate diagnostic review. Each tab-separated review row has four fields in order, with no header. Supply the label, one-based turn number, one of `pass`, `fail`, `uncertain` or `unscored`, and an explanation. Grade relevance and factuality independently of the action. A truthful explanation of a failed change can pass the reply review. A machine pass on a passive turn proves nothing about the answer.

The report preserves the original machine result, observed execution, speech delivery, rendering and independent reply grade as separate fields for each planned turn. Missing evidence prevents success. Malformed inputs, duplicated evidence and unscheduled observations are errors. Retain the inputs and any errors. Run one report per frozen plan. Repeated attempts belong in separate folders. A nonzero exit must be investigated even when all images look plausible.

This verifies a replay of the recorded endpoint. Identical pixels can hide replacement by a different object. Validate identity, expected membership, color and layer order separately against the observed scene. A nonzero pixel effect cannot establish legibility. The replay cannot certify intermediate animation, an actual desktop panel, capture authenticity, ASR accuracy or complete acoustic playback. Review these independently when required.
