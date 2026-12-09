---
name: orb-qta
description: Use when adding or editing Orb QTA cases, or when you see TestQTA, qta_test.go, or qta test. Read this before writing a case.
---

# Orb QTA

QTA cases live only in `qta/cases/<surface>/`. They are ordinary Go tests with a catalog entry, a full-flow comment, and named assertions.

## Before writing

1. Pick an existing surface: Hearing, Models, Discovery, Journal, Daemon, Facade, Store, Speech, Feed.
2. Read one case already in that directory and follow it.
3. A new surface needs three edits together: the directory, a tag constant in `qta/catalog`, and a blank import in `qta/cases/imports`.

Do not create `qta_test.go` next to product code. Do not add a `TestQTA` function to an existing `*_test.go`.

## One case, one file

File name is the snake_case case id, for example `qta/cases/hearing/chinese_sentence_enders_test.go`. The test function drops the `TestQTA` prefix: `TestChineseSentenceEnders`. The catalog id is `hearing.chinese-sentence-enders`.

The first comment is the whole flow, in execution order. It has Scene, Goal, Flow, and Value. Prepare, act, assert, and cleanup are all in Flow. A key step ends with `Expected:`. Each Flow step is one `qt.Step` with the same sentence. The code has no step the comment omits, and the comment has no step the code omits.

Register the case in `init`. Call `catalog.Bind` at the start of the test. The catalog has no owner field.

```go
func init() {
    catalog.Register(catalog.Case{
        ID: "hearing.chinese-sentence-enders",
        TimeoutMin: 1,
        Priority: catalog.High,
        Status: catalog.Ready,
        Tags: []catalog.Tag{catalog.Hearing, catalog.Hermetic},
        Test: "TestChineseSentenceEnders",
        Dir: "cases/hearing",
    })
}
```

## Tags

Exactly one surface tag. Exactly one of Hermetic or Live. Do not add Gate. A person adds Gate only after accepting the case.

Hermetic timeout defaults to 1 minute. Live defaults to 5. New cases default to Normal, and use High when they lock data loss, a lock, a secret, or barge-in.

`make check` runs Ready Hermetic cases. Live cases skip unless `ORB_IT=1`.

## Assertions

Use `qt.Step`, then `qt.Equal`, `qt.True`, `qt.NoError`, or `qt.ErrorIs`. The sentence says what failed. Do not write a bare `t.Fatal(err)` or "ok".

Cleanup uses `t.Cleanup`. Several inputs use `t.Run` with a readable name. Large fixtures go in `qta/resources/<surface>/`.

## Unexported symbols

Call the exported API when it is enough. When a case needs an unexported symbol, add `qta_export.go` in that package:

```go
//go:build orbqta

package journal
```

Exported names start with `QTA`. The file adds no behavior. `package main` cannot be imported. Move the helper into an existing importable package under `apps/orbd` first, with the same behavior.

## Check

From `qta/`:

```sh
go test -tags orbqta ./cases/hearing/ -run TestChineseSentenceEnders -count=1
go test -tags orbqta ./cases/imports/
```

`TestCatalog` fails when an id is duplicated, a field is missing, or a tag is illegal.
