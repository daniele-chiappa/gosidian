---
title: Cut, at each commit
type: pipeline
description: At each commit of git sync that touches documents/, each note added or changed is cut again into the collection documents (cut-note), and the paragraphs of a note deleted or moved go away. With keep_versions the paragraphs of before stay, superseded, with their dates (cut-versions).
tags: [{{PROJECT}}]
---

# Cut, at each commit

A commit too large to list its files (`files_listed: false`) cuts every
note of `documents/` again. Each note is a run of
[[{{PROJECT}}/pipelines/cut-note]].

| Setting | Where | Default |
|---|---|---|
| keep the paragraphs of before, with their dates | `keep_versions` of `settings` | `false`: a note's new paragraphs replace the old |
| remove the superseded paragraphs after a number of months | `prune_after_months` of `cutoff` | `0`: none is removed |

With `keep_versions: true` each note is a run of
[[{{PROJECT}}/pipelines/cut-versions]] instead: a paragraph that changes or
goes away stays in the collection with `status: superseded` and the date of
the commit in `until`, and the bot answers from the others only. The
collection grows with every change; `prune_after_months` bounds it, and
takes away the answers to a date older than that. gosidian's
docs/pipelines.md says what goes and what never does.

- **Turning it on**: a note takes its dates at its first cut after that.
  For all of them at once, start this pipeline from the Runs window with
  `{"files_listed": false, "commit": "<the commit's SHA>", "date": <its date, in seconds>}`.
- **Turning it off**: the next cut of a note removes its superseded
  paragraphs with the others.

```pipeline
trigger: {on: commit, folder: documents, match: "*.md"}
nodes:
  - id: settings
    use: starlark
    with:
      input: {keep_versions: false}
      code: |
        keep = input["keep_versions"]
        if type(keep) != "bool":
            fail("keep_versions: true or false")
        output = {"versions": keep, "pipeline": "pipelines/cut-versions" if keep else "pipelines/cut-note"}
  - id: files
    use: starlark
    with:
      input: {files: "{{ trigger.files }}", listed: "{{ trigger.files_listed }}"}
      code: |
        keep, gone = [], []
        for f in (input["files"] or []):
            if f["change"] == "deleted":
                gone.append(f["path"])
            else:
                if f["change"] == "renamed" and f.get("from"):
                    gone.append(f["from"])
                keep.append(f["path"])
        output = {"keep": keep, "gone": gone, "all": input["listed"] == False}
  - id: everything
    use: note.list
    when: "{{ files.all }}"
    with: {folder: documents, limit: 5000}
  - id: notes
    use: starlark
    after: [files, everything]
    with:
      input: {files: "{{ files }}", everything: "{{ everything.notes }}"}
      code: |
        if input["files"]["all"]:
            output = [n["path"] for n in (input["everything"] or [])]
        else:
            output = input["files"]["keep"]
  - id: drop
    use: database.delete
    after: [files]
    unless: "{{ settings.versions }}"
    each: "{{ files.gone }}"
    on_error: continue
    with: {collection: documents, filter: {doc: "{{ item }}"}}
  - id: close
    use: database.update
    after: [files]
    when: "{{ settings.versions }}"
    each: "{{ files.gone }}"
    on_error: continue
    with:
      collection: documents
      filter: {doc: "{{ item }}", meta: {status: {ne: superseded}}}
      meta: {status: superseded, until: "{{ trigger.date }}"}
  - id: cut
    use: pipeline.run
    after: [notes]
    each: "{{ notes }}"
    with:
      pipeline: "{{ settings.pipeline }}"
      input: {note: "{{ item }}", commit: "{{ trigger.commit }}", date: "{{ trigger.date }}"}
      wait: false
  - id: cutoff
    use: starlark
    after: []
    on_error: continue
    with:
      input: {prune_after_months: 0, now: "{{ run.created }}"}
      code: |
        # The midnight of this day, prune_after_months ago: the chunks superseded before it go.
        def first(k):
            # The days from 1970 to the first of the month k (year * 12 + month, January 0).
            y, m = (k - 2) // 12, (k - 2) % 12
            return y * 365 + y // 4 - y // 100 + y // 400 + (153 * m + 2) // 5 - 719468
        n, now = input["prune_after_months"], input["now"]
        output = {"prune": False}
        if n != None and n != 0:
            if type(n) != "int" or n < 0:
                fail("prune_after_months: a whole number of months, or 0 to keep every version")
            k = int(now[:4]) * 12 + int(now[5:7]) - 1 - n
            day = first(k) + min(int(now[8:10]), first(k + 1) - first(k)) - 1
            zone = 0 if now.endswith("Z") else (int(now[-5:-3]) * 60 + int(now[-2:])) * (-60 if now[-6] == "-" else 60)
            # An hour less: that day may have had another offset (summer time).
            before = day * 86400 - zone - 3600
            # An until before 2000 is no date in seconds: nothing to prune there.
            if before > 946684800:
                output = {"prune": True, "before": before}
  - id: prune
    use: database.delete
    after: [cutoff]
    when: "{{ cutoff.prune }}"
    on_error: continue
    with:
      collection: documents
      filter: {meta: {status: superseded, until: {gte: 946684800, lt: "{{ cutoff.before }}"}}}
```
