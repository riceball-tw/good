# good — build plan

`good` (goo driver): a fluent query builder that makes the native MongoDB Go driver v2 easy to use.

Built by porting [`sunday-driver`](../sunday-driver) one feature slice at a time, reviewing each
slice before it lands. Nothing is copied wholesale; every slice is read, judged, then written into
`good` with its fixes already applied.

- Package name: `good`. Import path `github.com/riceball-tw/good`.
- Port method: feature slices, most-used capability first. Each slice ends green and usable.
- Reference source: `../sunday-driver` (package `sunday`, 983 LOC, 4 files, tests passing).

## Design principles (inherited, keep on purpose)

1. **Embed, never wrap.** `Collection[T]` embeds `*mongo.Collection`, so every native method
   survives. No capability is lost by adopting `good`.
2. **The filter is readable bson.** `Query.Filter()` returns the `bson.M` a hand-writer would have
   produced — `{"status": "active"}`, not `{"status": {"$eq": "active"}}`.
3. **Nothing behind your back.** No soft deletes, no default scopes, no auto timestamps, no silent
   operator fallbacks. An unknown operator is an error.
4. **Deferred errors.** Build errors are recorded, surfaced by `Err()` and by every terminal method,
   so the chain stays flat.
5. **Caller options win.** Driver options passed to a terminal method are applied *after* the
   query's own, so they override.
6. **Escape hatches everywhere.** `$`-prefixed operator passthrough, `Raw()`, `Filter()`,
   `Pipeline()`, the embedded collection.

## Non-goals

Not an ORM. No relations, no migrations, no model lifecycle, no struct-tag-driven behaviour, no
connection management, no caching, no query result caching.

Batching a join is the one thing an ORM's `with()` does that survives this line, because it needs no
relation to be declared: `Keys` / `By` / `ByAll` in `join.go` are pure slice functions, and the `in`
query between them is written by the caller. No metadata, no lazy load, no identity map.

---

## Step 0 — repo prep (do before slice 1)

| # | Action | Note |
|---|---|---|
| 0.1 | Decide the fate of `good/sunday-driver/` | Byte-identical copy of `../sunday-driver`, has its own `.git`, untracked. Recommend: **delete it**, read the original at `../sunday-driver` while porting. Keeping it means the reference drifts and `.gitignore` noise. |
| 0.2 | Lower `go.mod` directive to `go 1.23` | Currently `go 1.26.5`. A library's directive is its **minimum**, so 1.26.5 forces every consumer onto 1.26.5. 1.23 is the true floor (`iter.Seq2`). mongo-driver v2 itself declares `go 1.19`. |
| 0.3 | `go get go.mongodb.org/mongo-driver/v2@v2.8.0` | Produces `go.sum`. |
| 0.4 | Add `.gitignore`, `LICENSE`, `Makefile` (or `taskfile`) with `vet`, `test`, `test-integration`, `lint` | Integration tests must be opt-in via env var, same as sunday-driver's `MONGO_URI` gate. |
| 0.5 | First commit: empty scaffold | So every slice below is a reviewable diff against a real baseline. |
| 0.6 | CI: GitHub Actions — `go vet`, `go test -race`, `go test` on a `mongo:8` service container | Add at 0.6 rather than at the end, so slices are verified as they land. |

Rename map for the whole port: package `sunday` → `good`; error text prefix `"sunday: …"` →
`"good: …"`; constructor `sunday.Coll[T]` → `good.Coll[T]`; doc examples updated in step 12.

---

## Slice order

Ordered by how often a real caller touches the feature. Each slice is one commit, ships green, and
is independently usable.

| Slice | Capability | Source in `../sunday-driver` |
|---|---|---|
| 1 | Collection, Query, `Where` comparison operators, `All`/`One`, `Decode`, `InsertAll` | `sunday.go:43-100`, `query.go:15-111,264-323`, `filter.go:37-97,119-179` |
| 2 | `Sort`, `Limit`, `Skip`, `Page`, `Select`, `Omit` | `query.go:196-262`, `filter.go:181-203` |
| 3 | `ID`, `IDHex` | `query.go:131-156`, `filter.go:205-218` |
| 4 | `Update` builder + write terminals | `update.go` (all), `query.go:454-544` |
| 5 | `Count`, `Exists` | `query.go:325-365` |
| 6 | String matching: `contains`, `starts with`, `ends with`, `like`, `regex` | `filter.go:73-117` |
| 7 | Composition: `Raw`, `AnyOf`, `$`-passthrough, array/meta operators | `query.go:106-129`, `filter.go:40-72` |
| 8 | `Clone` (deep) | `query.go:44-56`, `filter.go:220-267` |
| 9 | `Iter`, `Each` streaming | `query.go:367-429` |
| 10 | `FindOneAndUpdate`, `FindOneAndDelete` | `query.go:546-594` |
| 11 | `Pipeline`, `Aggregate` | `query.go:431-452`, `sunday.go:102-122` |
| 12 | `String()`, README, demo, doc.go, release prep | `query.go:158-190`, `README.md`, `demo.md` |

---

## Slice detail

### Slice 1 — core read path

**Done** — see the decisions log below.

Ship: `good.Coll[T]`, `Collection.Query/Where`, `InsertAll`, `Query` struct, `NewQuery`, `Err`,
`Filter`, `Where` for `= != > >= < <= in nin`, `merge` with the `$and` fallback, `All`, `One`,
`Decode`, errors `ErrBadOperator`, `ErrEmptyField`, `ErrNoCollection`.

Review before writing:
- `merge` (`filter.go:126-141`) is the subtlest code in the package. Confirm on paper: two
  compatible operator docs on one field merge (`{"age": {"$gte": 18, "$lt": 65}}`); an equality, or
  the same operator twice, falls to top-level `$and`; `andList` handles `nil`, `[]any`, `[]bson.M`
  and a single non-slice value. Decide whether the `default: []any{v}` branch is reachable — if it
  is only defensive, say so in a comment; if unreachable, drop it.
- `Where` mutates and returns the same query. Confirm this is the documented contract, not an
  accident (it is — see principle 4 and `Clone` in slice 8).
- Files: split as `good.go` (Collection, Decode), `query.go` (Query + read), `filter.go` (operator
  table, merge). Same shape as the source; it earned it.

Tests: table-driven operator → expected `bson.M`; unknown operator errors; empty field errors;
terminal on `NewQuery` returns `ErrNoCollection`; `Decode` returns non-nil empty slice (guards the
JSON `null` bug); same-field merge and `$and` fallback.

Integration: insert 3 docs, `All` with a filter, `One`, `mongo.ErrNoDocuments` on no match.

### Slice 2 — result shaping

Split in two, both **done**. **Slice 2a — projection** (`Select`, `Omit`, `Projection`, `setProj`,
`ErrMixedProjection`, the `includes`/`excludes` state, and `prepend` going live). **Slice 2b —
ordering and paging** (`Sort`, `SortDoc`, `Skip`, `Limit`, `Page`, `sortKey`, `setProj` widened to
`setKey`, `ErrBadPaging`, `ErrUnsortedPage`, `findOpts`/`findOneOpts`). See the decisions log below.

### Slice 3 — id lookup

**Done** — see the decisions log below. Shipped `ID`, `objectID`, `ErrBadID`. No `IDHex`: once `ID`
is strict on strings, `IDHex` is the same method with a narrower parameter type.

The open design question was `ID`'s hex heuristic — the package's only guess, contradicting
principle 3, since a collection with plain string `_id`s that happen to be 24 hex chars silently
matches nothing. Options weighed were (1) keep the heuristic plus a strict `IDHex` and document the
sharp edge, (2) make `ID` literal-only and require `IDHex` to convert, (3) put the key type on the
collection (`good.CollKey[User, string]`). Resolved as a fourth: `ID` strict on strings, literal for
every other type. Option 3 stays available as a later, additive change.

### Slice 4 — writes

**Done** — see the decisions log below. Shipped the `Update` builder (`Set`, `SetOnInsert`, `Unset`,
`Inc`, `Mul`, `Min`, `Max`, `Rename`, `CurrentDate`, `Push`, `AddToSet`, `Pull`, `PullAll`, `PopFirst`,
`PopLast`, `Op`, `Err`, `Doc`, package-level `Set`/`SetOnInsert`/`Unset`/`Inc`/`Push`) and the write
terminals `Update`, `UpdateOne`, `Upsert`, `Replace`, `Delete`, `DeleteOne`, with `ErrEmptyUpdate`,
`ErrBadUpdateOp`, `ErrUnfilteredWrite`, `ErrPagedWrite`, `ErrSortedDelete`.

The three open questions in the plan resolved as: `Update` becomes a struct with pointer receivers
rather than a `bson.M`, so the nil-receiver trap cannot exist and the type has somewhere to keep a
deferred error; `each`'s single-value collapse stays, documented, and repeated calls accumulate instead
of overwriting; and the sort asymmetry was measured against the v2.8.0 option structs rather than
inherited from the doc comments.

What the plan did not anticipate, and what the slice mostly turned out to be about: a `Query` reaches
both read and write terminals, so slice 2b's shaping options arrive at a write with nowhere to go. An
ignored `Limit` on a `Delete` removes every match; an ignored `Sort` on a `DeleteOne` removes an
arbitrary document. Both are now errors, along with the empty filter.

### Slice 5 — count and exists

**Done** — see the decisions log below. Shipped `Count` (honours skip and limit, ignores sort and
projection, takes `options.CountOptions`) and `Exists` (`_id`-only projection, ignores skip, limit and
sort, takes `options.FindOneOptions`). No new sentinels.

The carry-over issue (REVIEW #7) resolved as: `Exists` ignores the skip too, so it answers "does
anything match at all", and paging-aware existence is `Count() > 0`.

### Slice 6 — string matching

**Done** — see the decisions log below. Shipped `contains`, `starts with`/`startswith`,
`ends with`/`endswith`, `like` and `regex` on `Where`, with `ErrBadPattern` as the one new sentinel.
The quoting operators force `$options: "i"`; `regex` stays raw, flags included.

### Slice 7 — composition

**Done** — see the decisions log below. Shipped `Raw`, `AnyOf`, the `$`-prefixed operator passthrough and the
operators `all`, `size`, `exists`, `type`, `mod`, `elemMatch`/`elem match`, with `ErrEmptyOr` and
`ErrBadExists` as the two new sentinels, and `andList` widened to every slice kind.

`AnyOf(A,B).AnyOf(C,D)` composes as `(A∨B) ∧ (C∨D)`, pinned by name in
`TestDoubleAnyOfComposesRatherThanOverwriting` so a later `merge` refactor cannot lose one silently. No
`Nor`, `Not` or `And`: `Where` already ANDs, `$not` is a field operator and so arrives through the
passthrough, and `$nor` is one `Raw` call.

The compound cursor page carried in from slice 2b is in the README's paging section and in
`TestIntegrationCompoundCursorPageWalksEveryDocumentOnce`, still with no helper.

### Slice 8 — Clone

Ship: `Clone`, `deepCopy`.

Review: this was sunday-driver's one critical bug (shallow copy let a clone mutate its base through
shared nested operator docs) and is already fixed there. Port the fixed version **with its
regression tests**, and keep the comment explaining that leaf values are deliberately shared —
`merge` only ever writes into containers `good` itself built.

Tests: base unchanged after clone is extended on the same field with a second comparison operator;
deep independence through `bson.M` → `bson.M`, `bson.A`, `[]bson.M`, `bson.D`; `sort`/`proj` slices
independent (append on the clone must not clobber the base's backing array).

### Slice 9 — streaming

Ship: `Iter` (`iter.Seq2[T, error]`), `Each`.

Review: cursor closes on `break` (deferred close inside the `yield` loop), decode errors terminate
the sequence, `cur.Err()` is surfaced after the loop. Confirm a `check()` failure yields exactly one
`(zero, err)` pair and stops.

Tests: full walk; `break` mid-walk (assert no cursor leak via server `currentOp` or at minimum that
`Close` ran); error path with `NewQuery`; `Each` stops at the first `fn` error and returns it.

### Slice 10 — atomic find-and-modify

Ship: `FindOneAndUpdate` (defaults `ReturnDocument: After`), `FindOneAndDelete`. Both pass sort and
projection.

Review: the `After` default is a deliberate deviation from the driver's `Before`. Keep it — it is
what callers want — and document that `options.FindOneAndUpdate().SetReturnDocument(options.Before)`
overrides it (which works because of `prepend`).

Integration: the job-claiming race — N goroutines claiming from a queue of M pending docs, assert
exactly M claims and no double-claim.

### Slice 11 — aggregation bridge

Ship: `Pipeline()`, `Aggregate[R]`, `InsertAll`.

Review: `Pipeline` emits `$match → $sort → $skip → $limit → $project`. Verify that order is right
for a `$match` that carries into `$group` (it is; `$project` last means a projection cannot hide a
field a later stage needs — decide whether that is a footgun worth a doc note).

Tests: `Pipeline` carries all five stages, omits absent ones, and preserves order.
Integration: `$group` through `Aggregate[row]`.

### Slice 12 — docs and release

- `doc.go` with the package overview (port from `sunday.go:1-28`, retitled).
- `README.md` grows with each slice — it documents only what is implemented, never what is planned.
  **Do not copy sunday-driver's stale claims:** it advertised "around 700 lines" for a 983-line
  package and "Go 1.23+" against a `go 1.26.5` directive. Cite no line count at all, or generate it
  at release time.
- `String()` renders the filter, the sort, the skip, the limit and the projection — sunday-driver's
  `filter={"age":{"$gte":18}} sort={"age":-1} limit=20`, plus `proj=` and `skip=`, each omitted when
  unset.
- `String()` must render with **sorted** keys. Printing a `bson.M` uses the driver's Extended JSON
  in Go map order, which differs run to run (measured: 8 distinct renderings of one 4-key filter in
  200 calls), so an unsorted `String()` cannot be asserted on and reads differently in every log
  line. `example_test.go` already sorts via `encoding/json` for this reason.
- `demo.md`: the 17 side-by-side raw-driver-vs-`good` comparisons are the best selling document in
  sunday-driver. Port it, and re-verify every snippet compiles by keeping the compile-checked
  `example_test.go` in sync.
- `REVIEW.md` in `good` starts empty. Sunday-driver's is half-stale (items 1–5 and 10 are already
  fixed in its code); do not port it — the per-slice reviews above replace it.
- Tag `v0.1.0`.

---

## Decisions log

Recorded as each slice lands, so a later slice cannot silently contradict an earlier one.

**Step 0.** `go.mod` says `go 1.23`, verified: a file using `iter.Seq2` plus the driver's `bson`,
`mongo` and `options` packages builds and vets clean. sunday-driver's README claim that the driver's
dependency graph forces 1.25 was an artifact of tidying under Go 1.26.5 — that resolves
`golang.org/x/crypto v0.54.0`; under a `go 1.23` directive the same driver version resolves
`v0.33.0`, which needs only 1.23.

**Slice 1, error text.** Sentinel errors carry no `"good: "` prefix; the wrapper adds exactly one,
along with the call that failed: `good: Where("age", "bogus"): unknown operator "bogus"`.
sunday-driver put the prefix in *both* the sentinel and the wrapper, so its messages read
`sunday: Where("age", "bogus"): sunday: unknown operator "bogus"`. `check()` wraps
`ErrNoCollection` for the same reason. Consequence: printing a bare sentinel gives an unqualified
sentence, which is the accepted trade — every error a caller actually receives is wrapped.

**Slice 1, `InsertAll` pulled forward from slice 11.** Inserting is part of the most-used path (and
every integration test needs it to seed), so it ships with the core rather than with the aggregation
bridge.

**Slice 1, `andList` kept minimal.** Only `merge` writes `$and` today, always as `[]any`, so the
shape switch has just `nil` / `[]any` / one defensive default that keeps an unknown shape as a
single branch rather than dropping it. Slice 7 introduces `Raw`, which lets a caller supply `$and`
as `bson.A` or `[]bson.M` — note that `bson.A` is a *named* type and will **not** match a
`case []any`, so slice 7 must widen this function (reflection over slice kinds is the tidy way) and
test each shape. Shipping the wider version now would have shipped untestable code.

**Slice 1, `prepend` deferred to slice 2.** `All`/`One` have no options of their own until `Sort`,
`Select` and paging arrive, so caller options pass straight through and the helper would be dead
code.

**Slice 1, `in`/`nin` values unvalidated.** `cond` passes the value through blind, so
`Where("role", "in", "admin")` builds `{"$in": "admin"}` — a filter the server rejects at runtime,
not the build chain. This is accepted for slice 1: value *semantics* can never be build-time checked
(driver has no schema), and the only build-time win is *kind* enforcement via generics. If a later
slice wants that, the shape is typed methods that constrain the value to a slice — `WhereIn[E any]`
and `WhereNin[E any]` taking `[]E` make `WhereIn("role", "admin")` a compile error, at the cost of
adding two methods. (Per-op methods like `Gt` would buy operator-typo compile checks too, but they
redesign the whole API and are off the table.) Decision to revisit when slicing `Where`'s operator
surface.

**Slice 2a, split out of slice 2.** Projection ships on its own: it is the half of result shaping
whose mistakes are silent (a field that leaks, a mix the server rejects on the first real request),
while sort and paging are a driver option away and fail loudly. Each half is a reviewable commit that
ships green.

**Slice 2a, `Projection()` added.** sunday-driver has no accessor for the projection, so its only
assertion on one is through `Pipeline()`. `Filter()` is what makes a filter testable without a
server; a projection deserves the same, and it is the same escape hatch for a driver call this
package does not wrap. Returns the query's own `bson.D`, not a copy, exactly as `Filter()` does, and
`nil` until `Select` or `Omit` is called — no projection at all rather than an empty document, which
MongoDB reads as "include nothing but `_id`".

**Slice 2a, a repeated field overwrites in place.** sunday-driver appends to `q.proj` per field, so
`Select("name", "_id").Omit("_id")` — the shape its own doc comment advertises as the allowed
exception — builds `{"name": 1, "_id": 1, "_id": 0}`, a projection document with a repeated key.
Verified against mongo:8: the server rejects it with `(Location31250) Path collision at _id`, so the
one mix the doc comment promises is allowed is the one that does not run. `setProj` writes over the
existing entry where it already is, which keeps the order fields were named and makes the documented
exception true. Same fix covers `Select("a", "a")`.

**Slice 2a, `$`-prefixed projection fields refused.** `Select`/`Omit` reject a leading `$`
(`ErrReservedField`) the way `Where` does: the server rejects such a key in a projection too, and
build time is where a caller can still fix it. A `$` anywhere but the front is untouched, so the
positional `Select("tags.$")` still works.

**Slice 2a, `prepend` is live.** Deferred in slice 1 as dead code; `All` and `One` now set a
projection of their own, so the caller's options go after it. A caller's projection therefore
*replaces* the query's rather than merging with it — which is also why passing one cannot produce the
mixed-projection error the build-time check exists to prevent.

**Slice 2b, offset paging only; cursor paging is documentation.** MongoDB's own answer to deep paging
([`cursor.skip()`](https://www.mongodb.com/docs/manual/reference/method/cursor.skip/)) is a range query
on a unique key — `Where("_id", ">", last).Sort("_id").Limit(n)` — which `good` already expresses. So
no `After()`, no page-token codec, no `{items, total, pages}` type: the recipe ships as a README section
and an integration test that walks a collection with it. A compound cursor ("same `created_at`, bigger
`_id`") needs `$or`, which is slice 7; note it there rather than pulling `AnyOf` forward.

**Slice 2b, `Page` requires a sort** (`ErrUnsortedPage`). The manual's warning is that skip+sort without
a unique key gives inconsistent page boundaries; uniqueness cannot be checked from here — the package
cannot see a unique index — but *no sort at all* can, and unsorted paging has no defined meaning rather
than a risky one. So the check is the provable half, and uniqueness is a doc note naming `_id`. It lives
in `check()`/`Err()` via a deferred error on the query, not in `Page`, so `Sort` before `Page` and `Sort`
after `Page` both satisfy it — and every later terminal (`Count`, `Exists`, `Iter`) inherits it for free.
`Skip`/`Limit` alone stay unrestricted: "any twenty documents" is a real request; only a page *number*
implies an order.

**Slice 2b, negative `Skip` and `Limit` both error** (`ErrBadPaging`, shared with `Page`'s two range
checks). A negative skip has no meaning and the server rejects it. A negative limit does have one — the
driver reads it as "take that many, then close the cursor" — and this refuses it anyway, on the grounds
that it is far more often a bug than that request; `options.Find().SetLimit(-1)` still gets it, and wins.
The alternative considered was passing both through as sunday-driver does, which keeps `Page` the only
validating call and leaves a build-time-catchable negative skip to the server.

**Slice 2b, `$`-prefixed sort keys refused** (`ErrReservedField`, as in `Where`/`Select`/`Omit`). Unlike
the projection case the server would *accept* `{$natural: 1}`, so this is a real capability moved to the
hatch — `options.Find().SetSort(bson.D{{Key: "$natural", Value: 1}})`, which wins anyway. Bought with it:
`Sort("$nme")` is a build error rather than a server one, and `Sort` is not the one builder in the
package that lets `$` through.

**Slice 2b, `setProj` widened to `setKey`, and `sortDoc` became `sortKey`.** Upstream `Sort` appends to
`q.sort`, so `Sort("a").Sort("-a")` builds a sort document with two `a` keys — the same defect slice 2a
fixed for projections, and verified against mongo:8 the same way: the server rejects it with
`(Location7472500) $sort key must not contain duplicate keys (duplicate: 'a')`, so the upstream shape
does not run at all. One helper now enforces "a `bson.D` this package builds has no duplicate keys"
for both, which is why the parser is per-spec (`sortKey`) rather than per-document: `Sort` merges into
the sort already there. Consequence, documented and tested: a repeated key keeps its original position,
so the primary sort does not move. `sortKey` also trims a second time after stripping the sign —
upstream's `"- name"` yields the key `" name"`.

**Slice 2b, `One` ignores `Limit`.** `options.FindOneOptionsBuilder` has `SetSort`, `SetSkip` and
`SetProjection` but no `SetLimit`, so a limit on a query reaching `One` is inert. Documented rather than
an error, so a query built once and used both ways — and a `Clone` of a paged query in slice 8 — still
runs. `One` does honour sort and skip, which is what makes `Sort("age").Skip(1).One(ctx)` mean "the
second youngest".

**Slice 2b, `SortDoc()` rather than a second meaning for `Sort()`.** Same reasoning as `Projection()` in
2a: it is what makes the sort assertable without a server, and the escape hatch for a driver call this
package does not wrap. `Sort` is the builder, so the accessor needed its own name.

**Slice 2b, `All`/`One` build one options value.** The per-terminal `findOpts`/`findOneOpts` return `nil`
when the query shapes nothing, so a bare query still sends the driver no options at all and the caller's
slice is forwarded untouched. Four `prepend` calls would have worked too; one options value keeps the
"caller wins" story in exactly one place per terminal.

**Slice 3, `ID` is strict on strings and there is no `IDHex`.** Upstream `ID` guesses: a 24-character
hex string becomes an `ObjectID`, anything else is a literal. The guess reintroduces the exact failure
the method exists to prevent, in the mirror direction — a collection whose `_id` is a plain string,
holding a key that happens to be 24 hex characters, gets it converted and matches nothing, with no
error, because MongoDB compares types before values and the filter is legal. So a string now *must* be
a hex `ObjectID` (`ErrBadID` otherwise) and every other type is literal. Consequences: string-keyed
collections lose the `ID` shorthand and use `Where("_id", "=", id)`, which the error message names;
`IDHex` is dropped as a duplicate; there is no length heuristic left, since `bson.ObjectIDFromHex`
already rejects anything but 24 hex characters, so 23-char, 25-char and non-hex all give one error
rather than a passthrough. A named string type (`type Key string`) is not a `string` to a type
assertion and so passes through literally — which is the behaviour typed-id callers want, and is
tested. Option 3 from the slice plan (`CollKey[T, K]` carrying the key type) is unaffected and can
still be added later: it would make the string case *statically* impossible rather than deferred.

**Slice 4, `Update` is a struct with pointer receivers, not `type Update bson.M`.** Upstream's `Op`
re-points its own receiver copy when the map is nil, so `var u sunday.Update; u.Set(...)` discards the
call — mutate-in-place everywhere except from the zero value, which is the one place a caller cannot
tell. A struct with a pointer receiver makes the zero value work, and buys the thing a map cannot have:
somewhere to keep a deferred error, so `Set`/`Inc`/`Unset` can refuse a blank or `$`-prefixed field name
the way `Where`, `Select` and `Sort` already do. `Doc()` and `Err()` then match `Filter()`/`Projection()`
/`SortDoc()` and `Query.Err()`. The cost is that an `Update` is no longer itself a `bson.M`: `u["$bit"]
= …` becomes `u.Op("$bit", …)`, and a raw driver call takes `u.Doc()`. No capability goes with it, since
every write terminal takes an `any` — a hand-written `bson.M` or an aggregation pipeline is the escape
hatch, and it is passed through unchecked.

**Slice 4, package-level constructors for five operators only.** `Set`, `SetOnInsert`, `Unset`, `Inc`
and `Push` — the ones an update realistically starts with, the same five upstream chose. The other
eleven are reachable on the zero value (`var u good.Update; u.Mul(…)`), so nothing is unreachable, and
sixteen one-line duplicates would double the exported surface of the file for no new capability.

**Slice 4, `ErrEmptyUpdate` is a new refusal, not an earlier one.** The plan assumed the server rejects
an empty operator document. Measured against mongo:8 it does not: `{"$set": {}}` matches the document,
modifies nothing and returns no error, so the PATCH handler whose field map came out empty answers
"saved" having written nothing. That makes the build-time refusal worth more than a duplicated server
error, and it is the reason `Set(bson.M{})`, `Unset()`, `Push("tags")` and an `Update` with no operators
at all are all one sentinel. Two neighbouring claims did check out, and are quoted in the integration
test: `{"$set": {"$x": 1}}` gives *The dollar ($) prefixed field '$x' in '$x' is not allowed in the
context of an update's replacement document* and `{"$set": {"": 1}}` gives *An empty update path is not
valid*, which is why `ErrReservedField` and `ErrEmptyField` reach into an update document too.

**Slice 4, array operators accumulate across calls.** `Push("tags","a").Push("tags","b")` pushes both.
MongoDB allows one entry per field per operator, so upstream's `maps.Copy` overwrites the earlier call
and drops values with no error — the same silent-loss shape slice 2a fixed for a repeated projection
field, and the reason `$each` exists. It applies to `Push`, `AddToSet` and `PullAll`, the three that
take a value list; `Set` and `Pull` keep last-wins, since a later assignment or a later condition is
what the caller meant. An `$each` written through `Op` is appended to rather than replaced, so a
`$position` or `$slice` sitting beside it survives.

**Slice 4, a write refuses a skip or a limit** (`ErrPagedWrite`), where slice 2b chose to document
`One`'s inert `Limit` instead of erroring. The asymmetry is deliberate and rests on the consequence: an
ignored limit on `One` costs nothing, because one document comes back either way, while an ignored limit
on `Delete` removes every match. `Page` is caught by the same check, and still needs its sort first,
since `ErrUnsortedPage` comes from `Err()`.

**Slice 4, the sort asymmetry, measured.** In driver v2.8.0 `UpdateOneOptions` and `ReplaceOptions` have
a `Sort` field; `UpdateManyOptions`, `DeleteOneOptions` and `DeleteManyOptions` do not. So `UpdateOne`
and `Replace` pass the sort on (honoured from MongoDB 8.0), `Update` and `Delete` ignore it and say why
in the doc comment — order means nothing when every match is written — and `DeleteOne` **refuses** a
sorted query (`ErrSortedDelete`), because there the ignored sort changes which document is destroyed.
Its message names `coll.FindOneAndDelete`, the driver's own; slice 10 should point it at
`Query.FindOneAndDelete` once that exists.

**Slice 4, every write terminal refuses an empty filter** (`ErrUnfilteredWrite`). `users.Query().Delete(ctx)`
is the shortest thing that can be written and it empties the collection; the raw driver at least demands
`DeleteMany` *and* a `bson.M{}`. The one-document terminals are refused too — an unfiltered `DeleteOne`
or `Replace` writes an arbitrary document, which is never a request — so the rule is one sentence with
no exceptions. The escape hatch is the embedded collection, and an integration test walks it to show the
capability is intact.

**Slice 4, a write's own refusals outrank the missing collection.** `checkWrite` reports build errors
first (unchanged), then the empty filter, the skip or limit, the sort it cannot honour and the update's
own error, and only then `ErrNoCollection`. The rule is "what the caller can fix in the chain comes
first", the same one that puts a build error ahead of a missing collection on a read — and the
consequence is that `NewQuery` is enough to unit test a write path and to write a runnable doc example
for each refusal, exactly as `Filter()` and `Projection()` did for reads.

**Slice 4, `checkProjField` became `checkField`.** One helper now enforces "no blank and no
`$`-prefixed field name" for `Select`, `Omit` and every `Update` builder. `Where` keeps its own copy
because its message carries the operator too.

**Slice 4, `FindOneAndUpdate` and `FindOneAndDelete` stay in slice 10.** They are the sorted
single-document writes, so slice 4's `DeleteOne` refusal points at the driver's version in the meantime.
Pulling them forward would have made slice 4 the whole write surface in one commit.

**Slice 5, `Count` honours skip and limit; `Exists` ignores both.** The asymmetry is the answer to
REVIEW #7, and it rests on what each return type can carry. `options.CountOptions` in v2.8.0 has `Skip`
and `Limit` — the driver turns `CountDocuments` into `[{$match}, {$skip}?, {$limit}?, {$group}]`, read
from the source — so honouring them is the driver's own semantics, and `Count` means "how many this
query would return". A `bool` has nowhere to put "on this page": upstream's skip-honouring `Exists`
answers `false` for `Page(5, 20)` on a query with 50 matches, which reads as "no such thing" in the
guard clause it was written for. So `Exists` means "does anything match at all" and page-scoped
existence is `Count() > 0`, one call and already correct. The precedent for documenting rather than
erroring is slice 2b's inert `Limit` on `One`, and the line it drew holds here: a read that ignores an
option loses an answer, a write that ignores one loses data.

**Slice 5, the total for a pager is `Count` before `Page`, or `Skip(0).Limit(0)`.** No `CountAll`, no
`{items, total}` type: zero already means "not set" for both, so resetting is expressible, and the
common order — count, then page — needs nothing at all. Same reasoning as slice 2b's refusal to ship a
page-token codec.

**Slice 5, an unsorted `Page` is still an error at `Exists`.** `check()` runs first at every terminal,
so `Page(2, 20).Exists(ctx)` reports `ErrUnsortedPage` even though `Exists` then ignores the paging.
The mistake is the `Page` call, and which terminal follows it does not change that. Noted here because
slice 8's `Clone` meets the same rule.

**Slice 5, both terminals take driver options.** `Count` takes `options.CountOptions` and `Exists`
takes `options.FindOneOptions`, each prepended so the caller wins, as everywhere else — upstream's
`Exists` took none. That is also the escape hatch for a hint or a collation, and for a caller who
really does want the skip back (`options.FindOne().SetSkip(n)`).

**Slice 5, no `EstimatedCount` method.** The cheap count is a different question — it takes no filter
and belongs to the collection, not to a query — so it stays where it already is, on the embedded
`coll.EstimatedDocumentCount`, named in `Count`'s doc comment. Wrapping it would add a method that
ignores the query it hangs off.

**Slice 6, five string operators on `Where`, not five methods.** `contains`/`starts with`/`ends with`/
`like`/`regex` are values in the operator position, so they compose with everything `Where` already
does — the `$and` fallback, the field-name checks, the deferred error — and add no surface. The split
that matters is not method versus operator but quoted versus raw, and that one is in the names.

**Slice 6, the quoting operators force `$options: "i"` and cannot be talked out of it.** A search box
is the caller for all four, and a case-sensitive search from one is nearly always a bug rather than a
choice. The caller who really wants case sensitivity has `regex` with a `bson.Regex`, which is the
same escape hatch as everywhere else: the safe call is short, the sharp one is spelled out.

**Slice 6, `regex` stays raw, down to the flags.** Upstream's earlier version injected `$options: "i"`
into it, which is the ledger entry this slice closes: an escape hatch that edits the thing it passes
through is not one, and `$options` beside a `bson.Regex` is an error from the server rather than a
silently different pattern. Nothing is added, so `bson.Regex{Pattern: p, Options: "i"}` works and is
the documented way to ask for flags.

**Slice 6, a non-string pattern is `ErrBadPattern`, not `fmt.Sprint`.** Upstream had a `str(any)`
helper that formatted anything. The formatted value is then quoted and searched for, so a `bson.M`
becomes a hunt for the literal `map[$gt:3]` — legal, run, matches nothing, which is the failure this
package exists to refuse. A named string type is still text and is accepted, via `reflect.Kind`. That
is the opposite of `objectID`'s rule for a non-string and for the same reason: there another type is
another kind of key, here another type is not a pattern at all. `regex` is unchecked, since a
`bson.Regex` is a pattern too.

**Slice 6, an empty pattern is documented, not refused.** `contains("")` matches every document whose
field is a string, which is what "contains nothing" honestly means, and it is still a condition — a
document without the field does not match. The blank search box is real, but the fix for it is in the
handler that decided to build a filter, and a sentinel here would refuse a query that means exactly
what it says. Same line as slice 2b's inert `Limit` on `One`: document a read that surprises, refuse a
write that loses data.

**Slice 6, no `%`/`_` escape in `like`.** SQL's `ESCAPE` clause would make the pattern language bigger
in order to express a literal percent, which `contains("50%")` already expresses exactly. `like` is
for wildcards; the quoting operators are for literals.

**Slice 6, no `$text` and no Atlas Search.** `contains` is a scan on anything large, and the honest
answer to that is an index decision plus a different query language, neither of which is a builder
call. Said in the README rather than wrapped, so the ceiling is visible before it is hit.

**Slice 7, the `$`-passthrough is unchecked and keeps its case.** `Where("loc", "$near", v)` builds
`{"loc": {"$near": v}}` with no validation of the name, which is the one place this package lets a typo
reach the server: `$gtee` comes back as *unknown operator: $gtee* rather than as a build error. The sigil is
what buys it — a word is checked against the operator table, a `$`-name is the caller's to get right — and
without it every server release adds operators this package cannot express. Lowercasing the name would
break it outright: measured against mongo:8, `$elemmatch` is *unknown operator: $elemmatch*, so the
server's camelCase is load-bearing. Consequence, tested: `$eq` is **not** collapsed to a bare value the way
`=` is, since passed through means passed through.

**Slice 7, `exists` takes a bool and nothing else** (`ErrBadExists`). This is the one operator value that
is checked at build time, and the reason is that the server is happy to misread it. Measured against
mongo:8, `{"$exists": "false"}` and `{"$exists": ""}` both match the documents that *have* the field,
exactly as `true` does — BSON truthiness, not Go's or JavaScript's — so `?has_email=false` reaching an
unparsed filter answers the opposite question with no error anywhere. Every other value on `all`, `size`,
`type`, `mod` and `elemMatch` passes through, because the server names what is wrong with it: *Failed to
parse $size. Expected a number*, *$all needs an array*, *Unknown type name alias*, *malformed mod, needs to
be an array*, *$elemMatch needs an Object*. The line is the same one slice 4 drew for `{"$set": {}}`: refuse
what the server accepts and misreads, leave what it rejects to it. A named bool type is a bool, as a named
string type is a pattern in slice 6, and the truthiness rule stays available as `Where(f, "$exists", 1)` —
the passthrough shipping in the same slice is what makes the refusal cheap.

**Slice 7, `AnyOf` refuses no branches and an empty branch** (`ErrEmptyOr`). Upstream returns the query
unchanged for `Or()`. Both shapes are what a branch list built from a request looks like when the request
carried nothing, and neither means what it appears to: the server rejects `{"$or": []}` outright — *$or
argument must be a non-empty array* — while `{"$or": [{}]}` returns every document, verified against
mongo:8. So the endpoint that meant to narrow returns the whole collection, and `ErrUnfilteredWrite` cannot
see it, because the query does have a filter. One sentinel covers both, as `ErrEmptyUpdate` covers three
shapes, and the message names the branch: `good: AnyOf(branch 2): or has nothing to match on`.

**Slice 7, no `And`, `Nor` or `Not`.** `Where` already ANDs, so `And` would be a second spelling of the
default — and a worse one, since `Raw` merges into an existing field document where `$and` cannot. `$not`
is a *field* operator and therefore already reachable through the passthrough. `$nor` is
`Raw(bson.M{"$nor": ...})`. What `AnyOf` earns that these do not is the `[]bson.M` → `[]any` conversion loop
(README bug #5) on the composer people actually reach for; `$nor` is rare enough that spelling it out is
the honest cost. Same reasoning as slice 5's refusal of `CountAll` and `EstimatedCount`.

**Slice 7, `Raw` merges every key and merges them in sorted order.** Merging rather than replacing is the
point — a `Raw` on a field the query already has a condition on keeps both, exactly as a second `Where`
would — and it is what makes `AnyOf` composable, since `AnyOf` is `Raw` with one key. The sorted iteration is for
determinism: two keys that both fall to `$and` would otherwise land there in Go's map order, which differs
run to run, so no test could assert on the filter and no two log lines would agree. That is the same
property slice 12 needs for `String()`. Nothing inside a `Raw` is checked, including the blank and
`$`-prefixed field names `Where` refuses; an `$and` handed to a query that already has one is nested rather
than flattened, since AND inside AND means the same thing, and an integration test pins that the server
takes it.

**Slice 7, `andList` reads every slice kind and always returns a new slice.** The slice 1 note said `Raw`
would make a foreign `$and` reachable and that reflection over slice kinds was the tidy way; it is. A
`bson.A` is a named type that `case []any` does not catch, and read as one opaque branch it builds
`{"$and": [[…]]}`, which the server rejects — so the branches must be *flattened*, not wrapped. The copy is
the second half: appending in place would write a branch of this query into an array the caller passed to
`Raw` and may still hold, which is the one thing `merge`'s comment promises never happens. Cost is an
allocation per `$and` append on a filter with single-digit branches. Both halves have a test that fails
without them.

**Slice 7, note for slice 8.** `Raw` and `AnyOf` put branch lists in the filter — `[]any` of `bson.M`, and
whatever shape a caller handed to `Raw` — so `deepCopy` must walk `$and`/`$or` branches, not just nested
operator documents. The plan's slice 8 list already names `bson.A` and `[]bson.M`; this is why they matter.

## Carry-over issue ledger

Tracked so nothing is lost in the port. "Fixed upstream" = already correct in `../sunday-driver`.

| Source issue | Status | Handled in |
|---|---|---|
| `Clone` shallow copy corrupts base | Fixed upstream | Slice 8 (port fix + tests) |
| `ID` hex heuristic guesses | Heuristic removed, not documented around | Slice 3 (`ID` strict, `IDHex` dropped, done) |
| `regex` injected `$options:"i"` | Fixed upstream, kept raw and pinned by a test that asserts no `$options` key | Slice 6 (done) |
| Upstream `str(any)` formatted a non-string pattern with `fmt.Sprint` | Fixed: `ErrBadPattern`, with named string types still accepted | Slice 6 (done) |
| README claimed no count builder and no `$regex` | Fixed: both shipped, so the claims were removed | Slice 6 (done) |
| `Page` asymmetry | Fixed upstream | Slice 2b (done) |
| `Sort` appends, so a repeated key builds a duplicate-key sort document | Not previously raised | Slice 2b (`setKey`, done) |
| `sortDoc` trims before stripping the sign, so `"- name"` sorts by `" name"` | Not previously raised | Slice 2b (done) |
| Paging with no sort is undefined, and nothing flags it | Not previously raised | Slice 2b (`ErrUnsortedPage`, done) |
| `Select`/`Omit` mixing unvalidated | Fixed upstream | Slice 2a (done) |
| Empty field name unvalidated | Fixed upstream | Slice 1 |
| Sort inconsistent across write terminals | Verified against v2.8.0: `UpdateOne`/`Replace` carry it, `Update`/`Delete` ignore it, `DeleteOne` refuses it | Slice 4 (done) |
| `Exists` vs `Count` paging semantics | Resolved: `Count` honours skip and limit, `Exists` ignores both and means "any match at all" | Slice 5 (done) |
| Upstream `Exists` honours skip, so page 5 of 50 matches answers `false` | Not previously raised as a defect, only as a difference | Slice 5 (done) |
| README LOC claim stale | Open | Slice 12 |
| `go` directive too high for a library | Open | Step 0.2 |
| `Update.Op` on a nil map receiver | Fixed: `Update` is a struct with pointer receivers | Slice 4 (done) |
| `Push` twice on one field silently drops the earlier values | Not previously raised | Slice 4 (array operators accumulate, done) |
| Skip, limit and sort are inert on a write, so an ignored `Limit(10)` deletes every match | Not previously raised | Slice 4 (`ErrPagedWrite`, `ErrSortedDelete`, done) |
| An empty filter reaching a write empties the collection | Not previously raised | Slice 4 (`ErrUnfilteredWrite`, done) |
| The server accepts `{"$set": {}}` and reports a successful no-op | Not previously raised; contradicts what slice 4 was planned around | Slice 4 (`ErrEmptyUpdate`, done) |
| Doubled `sunday: ` prefix in wrapped errors | Not previously raised | Fixed in slice 1 |
| `andList` wraps rather than flattens a `bson.A` `$and`, building `{"$and": [[…]]}` | Not previously raised | Slice 7 (reflection over slice kinds, done) |
| Appending to a `$and` that came from `Raw` writes into the caller's array | Not previously raised | Slice 7 (`andList` copies, done) |
| Upstream `Or()` with no filters silently drops the condition, and an empty branch matches everything | Not previously raised | Slice 7 (`ErrEmptyOr`, done) |
| The server reads a non-bool `$exists` for truthiness, so `"false"` means "has the field" | Not previously raised | Slice 7 (`ErrBadExists`, done) |
| README claimed no `$or`, `$not` or `$elemMatch`, and cited stale symbol and sentinel counts | Fixed: the claims were removed and the counts are gone rather than corrected | Slice 7 (done) |
| `bson.M`'s own rendering has non-deterministic key order | Not previously raised | Slice 12 (`String()` must sort keys to be assertable) |

## Verification bar — every slice

1. `go vet ./...` clean.
2. `go test -race ./...` green; new behaviour has a test that fails without the change.
3. `go test` with `MONGO_URI` set — integration green, for slices that touch the server.
4. Public API has doc comments; every exported symbol says what it does *and* what it refuses to do.
5. One commit per slice, message names the decision made (if any).

## Phase 2 backlog — pick before slice 12 ships

Not planned in detail yet. Candidates, roughly by value:

- **Aggregation builder** — fluent `$group`/`$lookup`/`$unwind`/`$facet` on top of `Pipeline()`,
  typed through `Aggregate[R]`. The largest gap versus a real ORM, and the natural next layer.
- **Bulk write** — typed `BulkWrite` where models are built from `Query` + `Update` pairs.
- **Transactions** — `WithTransaction` wrapper that threads the session context so a `Query` inside
  the callback uses it without the caller re-plumbing ctx.
- **Index helpers** — declarative `EnsureIndexes` from a spec list; collection creation with
  validators.
- **Typed field names** — codegen or a `Field[T]` helper so `Where("agee", ...)` becomes a compile
  error instead of a query that matches nothing. Highest safety payoff, highest cost.
