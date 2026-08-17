# Limits and rules of the road

What `good` will not do, and the handful of behaviours worth knowing before you adopt it.

## "Why not just use the driver?"

You are. `Collection[T]` **embeds** `*mongo.Collection`, so this is the driver plus a builder — which
is what separates it from an ORM.

| The usual worry | Here |
|---|---|
| A wrapper hides driver features | `users.Indexes()`, `users.Watch()`, `users.BulkWrite()`, `users.Drop()` — all present, unchanged |
| I lose driver options | Every terminal takes them: `q.All(ctx, options.Find().SetLimit(20))`. Yours are applied last, so they win |
| I can't see the query it sent | `q.Filter()` is the `bson.M`. Print it, log it, assert on it, pass it to any driver call |
| It does things behind my back | No soft deletes, no default scopes, no automatic timestamps, no reflection, no struct tag magic |
| New error vocabulary to learn | `One` returns `mongo.ErrNoDocuments`; an empty insert returns `mongo.ErrEmptySlice` |
| Ripping it out later | `Filter()` gives you the filter, the embedded collection gives you the calls. Mechanical, not a rewrite |
| Another dependency tree | One require: the driver you already have |

Adoption is one line per collection: `users := good.Coll[User](db.Collection("users"))`.

## Not included, on purpose

- **No cursor-paging API.** No `After()`, no opaque page token, no `{items, total, pages}` result
  type. Cursor paging is `Where("_id", ">", lastID).Sort("_id").Limit(n)` — the manual's own recipe,
  already expressible — and a total count is a second query this package will not hide from you. See
  [deep paging](reference.md#deep-paging).
- **No aggregate builder.** Use the embedded driver — `users.Aggregate(ctx, pipeline)`, with
  `q.Filter()` as the `$match` stage if you built one. A pipeline is a data structure, and wrapping it
  would be a second language for the one the manual already documents.
- **No approximate count.** `Count` is the accurate one; `users.EstimatedDocumentCount(ctx)` is the
  O(1) reading, and it takes no filter because it cannot have one.
- **No `And`, `Nor` or `Not` method.** `Where` already ANDs, `$not` is a field operator arriving
  through the `$`-passthrough, and `$nor` is `Raw(bson.M{"$nor": ...})`. Each would be a second
  spelling of something already here.
- **No text-index or Atlas Search wrapper.** `contains` is a regular expression, not `$text`. When a
  scan is too slow, that is an index decision and a different query language, both of which stay
  yours.
- **No indexes, transactions or change streams.** Already on the embedded collection, unchanged.
- **No schema, no migrations, no relations, no lazy loading, no identity map.** It is a query builder,
  not an ORM, and that is the ceiling by design. What an ORM's `with()` is *for* — one extra query
  instead of one per row — is [`Keys`, `By` and `ByAll`](reference.md#keys-by-and-byall), three
  functions over a slice. They declare no relation and issue no query: you write the `in` query
  yourself, so the join has no metadata to register, nothing to fire lazily inside a template, and no
  identity map deciding which copy of a document is the real one.

If you need those, you need something else, and this package will not be quietly in your way while
you use it.

## Rules of the road

- **A query is mutable.** Chaining changes the query and returns the same one, like the driver's own
  options builders. So a `*Query` is one request's, not a reusable base: build it from the collection
  each time, and do not share one across goroutines. A `Collection` holds no per-query state and is
  safe to share.
- **An `Update` is mutable too**, and belongs to one write for the same reason. Its zero value works,
  so `var u good.Update` then `u.Set(...)` needs no constructor.
- **Nothing is added behind your back.** No soft deletes, no default scopes, no automatic timestamps,
  no operator guessed from a typo.
- **Two conditions never become one.** `Where`, `Raw` and `AnyOf` merge into what is already there —
  sharing an operator document when they can, going under `$and` when they cannot. Nothing you asked
  for is dropped, and a second `AnyOf` is an AND of two ORs rather than a replacement.
- **A write says no rather than ignoring you.** An option a write command cannot carry is an error,
  not a silent drop, and an empty filter is an error rather than the whole collection.
- **Caller options win.** Driver options passed to a terminal method are applied last.
- **The driver is never hidden.** Collection embedded, filter readable, escape hatch one method away.
