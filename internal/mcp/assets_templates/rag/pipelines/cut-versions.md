---
title: Cut a note, keeping its versions
type: pipeline
description: One note of documents/ cut into paragraphs (note.sections); those new or changed are stored in the collection documents beside the old ones, which are closed with status superseded and the commit's date. cut starts it in place of cut-note when keep_versions is on.
tags: [{{PROJECT}}]
---

# Cut a note, keeping its versions

[[{{PROJECT}}/pipelines/cut]] starts it for each note when its
`keep_versions` is on. Input: `note`, and the `commit` (its SHA) and
`date` (in seconds) from which this text of the note holds.

Each paragraph is stored with these keys in its meta:

| Key | |
|---|---|
| `status` | `active`, or `superseded` once it changed or went away |
| `since`, `until` | the dates, in seconds, from and until which it holds; `until` is 253402300799, the end of the year 9999, while active |
| `commit` | the commit that brought it |

- **What the bot reads**: [[{{PROJECT}}/pipelines/answer]] leaves the
  superseded paragraphs out. The state at a date `d` is the filter
  `{meta: {since: {lte: d}, until: {gt: d}}}`.
- **Only what changed is stored**: a paragraph with the text it had stays as
  it is, and costs no embedding.
- **Paragraphs stored before `keep_versions` was on** have no dates: they
  take this cut's, so what the collection says of a date starts there.
- The new paragraphs are stored before the old ones are closed. A run that
  stops halfway leaves both active, and the note's next cut puts it right.

```pipeline
trigger: {on: manual}
nodes:
  - id: version
    use: starlark
    with:
      input: {commit: "{{ trigger.commit }}", date: "{{ trigger.date }}"}
      code: |
        c = input["commit"] or ""
        if len(c) < 12 or not input["date"]:
            fail("commit (its SHA) and date (in seconds): the version of the paragraphs")
        output = {"id": c[:12], "commit": c, "date": int(input["date"])}
  - id: sections
    use: note.sections
    with: {path: "{{ trigger.note }}", levels: [paragraph], version: "{{ version.id }}"}
  # The collection is made at the first store: before that there is nothing to list.
  - id: archive
    use: database.collections
  - id: made
    use: starlark
    with:
      input: "{{ archive.collections }}"
      code: |
        output = "documents" in [c["name"] for c in (input or [])]
  - id: stored
    use: database.list
    when: "{{ made }}"
    with:
      collection: documents
      filter: {doc: "{{ sections.doc }}", meta: {status: {ne: superseded}}}
      limit: 5000
      fields: [id, meta.base, meta.hash, meta.since]
  - id: changes
    use: starlark
    after: [sections, stored]
    with:
      input: {chunks: "{{ sections.chunks }}", stored: "{{ stored.chunks }}", next: "{{ stored.next }}", version: "{{ version }}"}
      code: |
        if input["next"]:
            fail("more than one page of active paragraphs for this note")
        v = input["version"]
        chunks = input["chunks"] or []
        now = {c["meta"]["base"]: c["meta"]["hash"] for c in chunks}
        ids = [c["id"] for c in chunks]
        active = {"status": "active", "since": v["date"], "until": 253402300799, "commit": v["commit"]}
        same, undated, old = {}, [], []
        for s in input["stored"] or []:
            m = s.get("meta") or {}
            base = m.get("base") or ""
            if base in now and now[base] == m.get("hash") and base not in same:
                same[base] = True
                if not m.get("since"):
                    undated.append(s["id"])
            elif s["id"] not in ids:
                old.append(s["id"])
        new = [dict(c, meta=dict(c["meta"], **active)) for c in chunks if c["meta"]["base"] not in same]
        closed = {"status": "superseded", "until": v["date"]}
        output = {
            "batches": [new[i:i + 200] for i in range(0, len(new), 200)],
            "updates": [{"ids": old[i:i + 500], "meta": closed} for i in range(0, len(old), 500)] +
                       [{"ids": undated[i:i + 500], "meta": active} for i in range(0, len(undated), 500)],
        }
  - id: store
    use: database.upsert
    each: "{{ changes.batches }}"
    with: {collection: documents, chunks: "{{ item }}"}
  - id: close
    use: database.update
    each: "{{ changes.updates }}"
    with: {collection: documents, ids: "{{ item.ids }}", meta: "{{ item.meta }}"}
```
