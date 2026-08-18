# Reference

Per-method semantics. The [cheatsheet in the README](../README.md#the-whole-api) is the shape of the
API; this is the fine print. Most snippets here have a compiled counterpart in `example_test.go`
(`go test` runs them), and every behaviour stated is covered by a test.

[Where](#where) · [AnyOf](#anyof) · [Raw](#raw) · [ID](#id) · [Select / Omit](#select-and-omit) ·
[Sort](#sort) · [Skip / Limit / Page](#skip-limit-and-page) · [Reading](#reading) ·
[Count / Exists](#count-and-exists) · [Writing](#writing) · [Update builder](#the-update-builder) ·
[InsertAll / Decode](#insertall-and-decode) · [Keys / By / ByAll](#keys-by-and-byall) ·
[Inspectors](#inspectors) · [Errors](#errors)

## `Where`

Conditions join with AND. Equality produces a bare value, exactly as you would have written it by
hand — not `{"$eq": ...}`.

```go
users.Where("age", ">=", 18).Where("status", "=", "active")
// {"age": {"$gte": 18}, "status": "active"}
```

Operator case and surrounding spaces are forgiven: `"  GTE "` is `>=`. A **word** not in the table
below is an error. A name starting with `$` is not checked at all and goes to the server as spelled,
which is how an operator this package has never heard of still works:

```go
users.Where("loc", "$near", bson.M{"$geometry": p})
users.Where("age", "$not", bson.M{"$gt": 5})                       // $not is a field operator
users.Where("loc", "$near", p).Where("loc", "$maxDistance", 500)   // one field document
```

Case is kept for `$`-names because the server's are camelCase and it rejects the rest — `$elemmatch`
is `unknown operator: $elemmatch`. That is the trade the `$` makes: a word is yours to spell from the
table, a `$`-name is yours to get right.

Array and meta operators pass their value through, since a wrong one comes back named:
`{"$size": "1"}` is `Failed to parse $size. Expected a number`. `exists` is the exception and takes a
bool (`ErrBadExists` otherwise) — [footgun #18](footguns.md#18-the-exists-that-was-a-string) is why.

**Field names** are used exactly as given, so dotted paths reach into subdocuments
(`Where("address.city", "=", "Taipei")`). Two names are refused: blank or all-spaces
(`ErrEmptyField`), and anything starting with `$` (`ErrReservedField`) — those belong to the query
language, and `$and` in particular is where merged conditions go.

### Quoting operators

`contains`, `starts with`, `ends with` and `like` are the ones a search box can reach. Every
regular-expression metacharacter in the value becomes a literal, and the match ignores case:

```go
users.Where("name", "contains", "C++")        // {"$regex": "C\\+\\+", "$options": "i"}
users.Where("name", "starts with", "Ada")     // {"$regex": "^Ada", "$options": "i"}
users.Where("email", "ends with", ".org")     // {"$regex": "\\.org$", "$options": "i"}
users.Where("name", "like", "%bo_b%")         // {"$regex": "^.*bo.b.*$", "$options": "i"}
```

`like` takes the SQL pattern: `%` is any run of characters, `_` any single one, everything else a
literal, anchored at both ends — so `like("ada")` is an exact match, not a substring search. A
literal `%` has no `like` spelling; that search is `contains("50%")`.

They take a string, and a named string type counts. Anything else is `ErrBadPattern` rather than the
`fmt.Sprint` of itself, which would be quoted and searched for: a `bson.M` handed to `contains` would
look for the literal `map[$gt:3]`. A number meant as text is `fmt.Sprint` at the call site, where you
can see it.

An empty pattern is not an error and is not "no condition" — every string contains the empty string,
so it matches every document whose field is a string. Check a blank search box before building a
filter out of it.

The cost: a quoted pattern cannot use an index the way a prefix can, except `starts with`, which
anchors at the front and therefore can. `contains` on a large collection is a scan; MongoDB's text
index or Atlas Search is the answer for that, and neither is what this operator is.

`regex` is the escape hatch, passed through exactly as given with nothing added — which is what makes
`bson.Regex` the way to ask for flags, since the server rejects one beside an `$options` key:

```go
users.Where("name", "regex", "^a.*z$")                                  // {"$regex": "^a.*z$"}
users.Where("name", "regex", bson.Regex{Pattern: "^a", Options: "i"})   // flags, on purpose
```

Never hand `regex` a value from outside the program.
[Footgun #16](footguns.md#16-the-search-box-that-was-a-program) is what happens when you do.

## `AnyOf`

```go
users.Where("status", "=", "active").AnyOf(bson.M{"role": "admin"}, bson.M{"role": "owner"})
// {"status": "active", "$or": [{"role": "admin"}, {"role": "owner"}]}
```

A branch is a filter document, so another query's `Filter()` is a branch, and nothing inside one is
checked — it is `Raw`'s escape hatch one branch at a time.

Called twice it **composes**: the second `$or` cannot share the key, so it goes under `$and` and both
are in force.

```go
users.Query().
	AnyOf(bson.M{"role": "admin"}, bson.M{"role": "owner"}).
	AnyOf(bson.M{"region": "eu"}, bson.M{"region": "us"})
// (admin or owner) and (eu or us)
```

No branches, or an empty branch among them, is `ErrEmptyOr` — both are what a branch list built from
a request looks like when the request carried nothing, and neither means what it appears to. The
server rejects an empty `$or` outright; a branch of `{}` matches **every** document, so the query
meant to narrow returns the collection, and it still counts as filtered for `ErrUnfilteredWrite`.

There is no `And`, `Nor` or `Not`. `Where` already ANDs, `$not` is a field operator arriving through
the `$`-passthrough, and `$nor` is a `Raw` away.

## `Raw`

A hand-written filter, joined with AND. Nothing in it is checked — field names, operator names and
values are yours, including the blank and `$`-prefixed names `Where` refuses.

```go
users.Where("status", "=", "active").
	Raw(bson.M{"$expr": bson.M{"$gt": []any{"$spent", "$budget"}}})

users.Query().Raw(bson.M{"loc": bson.M{"$nearSphere": p, "$maxDistance": 500}})
users.Query().Raw(bson.M{"$nor": []any{bson.M{"role": "admin"}}})
```

Each key is **merged**, so nothing is replaced — a field already under a condition keeps both,
sharing an operator document when it can and going under `$and` when it cannot:

```go
users.Where("age", ">=", 18).Raw(bson.M{"age": bson.M{"$lt": 65}})
// {"age": {"$gte": 18, "$lt": 65}}
```

Keys merge in sorted order, so the filter comes out the same every run — two keys that both fall to
`$and` would otherwise land there in either order, since Go randomises map iteration.

## `ID`

```go
users.Query().ID("507f1f77bcf86cd799439011")   // {"_id": ObjectID("507f...")}
users.Query().ID(42)                           // {"_id": 42}
users.Query().ID(someOID)                      // {"_id": ObjectID(...)}
```

A **string** must be a 24-character hex `ObjectID` and becomes one — that is the id a URL or JSON
body carries. **Any other type** is used as given, so integer, UUID and custom key types keep
working. A named string type (`type Key string`) counts as another type: only a plain string is
converted.

A string that is not a hex `ObjectID` is `ErrBadID`, not a literal match:

```go
users.Query().ID("user-42").One(ctx)
// good: ID("user-42"): not a 24-character hex ObjectID; for a string _id use Where("_id", "=", id)

users.Where("_id", "=", "user-42").One(ctx)   // what a string _id wants
```

`ID` is a builder, not a terminal, so it composes with everything else. Calling it twice puts the
second id in `$and` like any other repeated equality, giving a filter that matches nothing rather
than a silently chosen winner.

## `Select` and `Omit`

```go
users.Where("age", ">=", 18).Select("name", "email")   // {"name": 1, "email": 1}
users.Query().Omit("password_hash")                    // {"password_hash": 0}
```

`Select` names the fields you want; `_id` comes back anyway unless you `Omit` it. `Omit` names the
fields you do not want and leaves the rest alone. Both take any number of fields and keep the order
you named them in. Naming a field twice sets it once — the last call for that field wins, since the
server rejects a projection document with a repeated key.

Mixing the two is `ErrMixedProjection` in either order, because MongoDB rejects such a projection at
query time. `Omit("_id")` is its one exception and this package's one exception:

```go
users.Query().Select("name").Omit("_id")     // fine: {"name": 1, "_id": 0}
users.Query().Select("name").Omit("email")   // ErrMixedProjection
users.Query().Omit("email").Select("name")   // ErrMixedProjection
```

Field names follow the `Where` rules, so `Select("address.city")` and the positional `Select("tags.$")`
work, while blank (`ErrEmptyField`) and `$`-prefixed (`ErrReservedField`) names are refused.

## `Sort`

```go
users.Query().Sort("-created_at", "_id")   // {"created_at": -1, "_id": 1}
```

A leading `-` is descending, `+` or nothing ascending. Keys are sorted by in the order you name them,
so the first is the primary sort — which is the reason for the string spec: a `bson.M` would give the
driver a different primary key every run.

Naming a key twice sets it once, in the position it was first named, so `Sort("a", "b").Sort("-a")`
is `{a: -1, b: 1}` and the primary sort does not move.

A spec with no field name left — `""`, `"-"`, `"+"` — is `ErrEmptyField`, because an empty sort
document means no sorting at all while reading as though sorting was set. A `$`-prefixed name is
`ErrReservedField`, which rules out `$natural`; pass that as a driver option, which wins anyway.

## `Skip`, `Limit` and `Page`

```go
users.Query().Sort("name").Skip(10).Limit(20)
users.Query().Sort("-created_at", "_id").Page(2, 20)   // skip 20, limit 20
```

`Page` is 1-based. Either argument below 1 is `ErrBadPaging` — a page of `0` is refused rather than
read as the first page, since it usually means an unvalidated query string reached the call — and a
negative `Skip` or `Limit` is the same error. Zero means unset for both, which is what the driver
already reads a limit of 0 as.

A page so far out that `(page-1)*perPage` does not fit in an `int64` is the same error. The
multiplication wraps around, and a wrap landing on a positive skip would answer page `1<<62` with
page 1 and no error:

```go
users.Query().Sort("_id").Page(1<<62+1, 4)   // good: Page(4611686018427387905, 4): paging value out of range
```

Paging a query with no sort is `ErrUnsortedPage`. `Sort` may come before or after `Page`; the check
runs at the terminal method.

Sort on something unique. `_id` is the easy choice, as a tiebreaker after the key you actually care
about: [the manual's warning][skip] is that documents inside a run of tied values come back in no
fixed order, so one can appear on two pages, or on none, while the collection is being written to.

### Deep paging

A skip makes the server scan and discard everything before it, so it gets slower as the page number
grows. The [recommended alternative][skip] is a range query on a unique key, which needs nothing this
package does not already have:

```go
// Offset paging: fine for a few pages, and it can jump straight to page 40.
page, err := users.Query().Sort("-created_at", "_id").Page(2, 20).All(ctx)

// Cursor paging: no skip, so page 40 costs what page 1 costs. Each request
// carries the last _id it saw instead of a page number.
page, err := users.Query().Where("_id", ">", lastID).Sort("_id").Limit(20).All(ctx)
```

That is the whole of it, which is why there is no `After()` and no page-token type. A compound cursor
— sort key not unique, so the boundary is "a smaller `created_at`, **or** the same one and a bigger
`_id`" — is an OR, and `AnyOf` is where it lives:

```go
page, err := users.Query().
	AnyOf(
		bson.M{"created_at": bson.M{"$lt": last.CreatedAt}},
		bson.M{"created_at": last.CreatedAt, "_id": bson.M{"$gt": last.ID}},
	).
	Sort("-created_at", "_id").
	Limit(20).
	All(ctx)
```

Still no helper: the shape depends on how many keys the sort has and which way each one goes, and a
helper would have to be told all of that anyway. `TestIntegrationCompoundCursorPageWalksEveryDocumentOnce`
walks a collection with ties in it this way, so the recipe is checked rather than just written down.

[skip]: https://www.mongodb.com/docs/manual/reference/method/cursor.skip/

## Reading

```go
all, err := users.Where("age", ">=", 18).All(ctx)  // []User, never nil
one, err := users.Where("email", "=", e).One(ctx)  // User

if errors.Is(err, mongo.ErrNoDocuments) {          // the driver's own sentinel
    // not found
}
```

`One` honours the sort, the skip and the projection, so `Sort("age").Skip(1).One(ctx)` is the second
youngest. `Limit` has no effect on it: the driver's `FindOne` has no limit to set.

Both take driver options as trailing arguments, applied after the query's own so they win:

```go
users.Query().Sort("-age").All(ctx,
    options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))   // sorted by name
```

## `Count` and `Exists`

```go
n,  err := users.Where("status", "=", "active").Count(ctx)   // int64
ok, err := users.Where("email", "=", e).Exists(ctx)          // bool
```

`Count` honours the skip and the limit, so a count and the page it belongs to agree. The total a
pager needs is the count of the query before it was paged — or with the paging set back to zero,
which is the same as never having called it:

```go
q := users.Where("status", "=", "active").Sort("-created_at", "_id")

total, err := q.Count(ctx)                   // every match
page,  err := q.Page(2, 20).All(ctx)
total, err = q.Skip(0).Limit(0).Count(ctx)   // asked in the other order
```

It ignores the sort and the projection, because the count command takes neither. It is the accurate
count, including for an empty filter, so it costs a pass over the matches; the O(1) approximation is
`users.EstimatedDocumentCount(ctx)` on the embedded driver collection, and it takes no filter.

`Exists` asks for one document and only its `_id`, so the server stops at the first hit. It ignores
paging as well, and answers the same question on a paged query as on the query it was paged from — a
`bool` has nowhere to put "on this page", and one answering `false` for page 5 of something with 50
matches would read as "no such thing". Ask a number for that:

```go
anyAtAll,   err := q.Exists(ctx)
onThisPage, err := q.Page(5, 20).Count(ctx)   // > 0
```

Nothing matched is `(false, nil)`. Every other error comes back as it is, so an unreachable server is
never reported as "nothing matched". An unsorted `Page` is still `ErrUnsortedPage` on both, paging
ignored or not: the mistake is the `Page` call, not the terminal that follows it.

## Writing

```go
u := good.Set(bson.M{"status": "active"}).Inc("version", 1).CurrentDate("updated_at")

res, err := users.Where("status", "=", "trial").Update(ctx, u)     // every match
res, err := users.Query().ID(id).UpdateOne(ctx, u)                 // one match
res, err := users.Where("day", "=", d).Upsert(ctx, u)              // update or insert
res, err := users.Query().ID(id).Replace(ctx, doc)                 // whole document
res, err := users.Where("age", "<", 0).Delete(ctx)                 // every match
res, err := users.Where("age", "<", 0).DeleteOne(ctx)              // one match
```

`res.MatchedCount` is the count that answers "was it there". An update setting a field to the value
already stored matches a document and modifies none, so reading `ModifiedCount` as "found" is a 404
waiting to happen.

The update is an `any`, so nothing here has to know about the operator you need:

```go
users.Query().ID(id).UpdateOne(ctx, bson.M{"$set": bson.M{"name": "Ada"}})   // hand-written
users.Query().ID(id).UpdateOne(ctx, mongo.Pipeline{...})                     // or a pipeline
```

**What a write refuses.** Skip, limit and page are `ErrPagedWrite`; an empty filter is
`ErrUnfilteredWrite`; a sort on `DeleteOne` is `ErrSortedDelete`. A sort on `UpdateOne` and `Replace`
is honoured (MongoDB 8.0 and up), and on `Update` and `Delete` it is ignored, because order means
nothing when every match is written.

**Upsert.** The inserted document is built from the update and from the filter's **equality**
conditions only, which is MongoDB's rule and not this package's: after
`Where("age", ">", 18).Upsert(...)` the inserted document has no `age` at all. `SetOnInsert` is how a
`created_at` survives an upsert that turns out to be an update.

## The `Update` builder

The zero value is ready to use, and every method returns it, so calls chain. `Set`, `SetOnInsert`,
`Unset`, `Inc` and `Push` also exist as package functions that start a chain (`good.Set(...)`).

| Method | Operator |
|---|---|
| `Set`, `SetOnInsert`, `Unset` | `$set`, `$setOnInsert`, `$unset` |
| `Inc`, `Mul`, `Min`, `Max` | `$inc`, `$mul`, `$min`, `$max` |
| `Rename`, `CurrentDate` | `$rename`, `$currentDate` |
| `Push`, `AddToSet` | `$push`, `$addToSet` (`$each` when there is more than one value) |
| `PushSlice`, `PushSort`, `PushPosition` | `$push`'s `$slice`, `$sort`, `$position` modifiers |
| `Pull`, `PullAll`, `PopFirst`, `PopLast` | `$pull`, `$pullAll`, `$pop: -1`, `$pop: 1` |
| `Op` | anything else — `u.Op("$bit", bson.M{"flags": bson.M{"or": 4}})` |

`Doc()` is the `bson.M` it built and `Err()` the first thing wrong with it — the same contract as
`Filter()` and `Err()` on a query. An update that would write nothing is `ErrEmptyUpdate`; an `Op`
name not starting with `$` is `ErrBadUpdateOp`.

Repeated calls merge: two `Set`s share one `$set`, and two `Push`es on one field push both values,
because MongoDB allows one entry per field per operator and overwriting would drop values silently.
Setting one field twice keeps the later value, as an assignment does.

`PushSlice`, `PushSort` and `PushPosition` set `$push`'s modifiers, in whichever order they run
relative to `Push` itself — the server requires `$each` alongside all three, and whichever call
reaches the field first builds it, empty if there is no `Push` yet:

```go
u := good.Push("log", entry).PushSlice("log", -100)
// {"$push": {"log": {"$each": [entry], "$slice": -100}}}   — capped to the last 100
```

Calling one of the three again for the same field replaces the value, as `Set` replaces a value; they
do not apply to `AddToSet`, since MongoDB has no `$slice`, `$sort` or `$position` for it.

Merging reads an array a caller wrote through `Op` in whatever shape it arrived — `bson.A`, `[]any`,
`[]string` — so pushing onto one appends rather than burying it a level deeper:

```go
u := new(good.Update).
    Op("$push", bson.M{"tags": bson.M{"$each": bson.A{"go"}, "$position": 0}}).
    Push("tags", "db")
// {"$push": {"tags": {"$each": ["go", "db"], "$position": 0}}}   — $position kept, nothing nested
```

Build through the pointer: an `Update` copied by value shares the document built so far but carries
its own error, so an error recorded on the copy is reported by neither the original nor the write it
is passed to.

## `InsertAll` and `Decode`

```go
res, err := users.InsertAll(ctx, []User{{Name: "Ada"}, {Name: "Bob"}})
```

An empty or nil slice is the driver's error, not this package's: check
`errors.Is(err, mongo.ErrEmptySlice)`. Inserting nothing is not quietly reported as success.

```go
cur, err := users.Find(ctx, bson.M{"name": "Eve"})
found, err := good.Decode[User](ctx, cur, err)
```

`Decode` takes the error from the call that produced the cursor, closes the cursor, and never returns
nil. A nil cursor with no error is `ErrNilCursor` — the driver returns one or the other, never
neither, so that pairing is a caller mistake worth reporting rather than reading back as an empty
match.

## `Keys`, `By` and `ByAll`

Joining without a query per row is three steps, and two of them are already this package:

```go
posts, err := posts.Where("published", "=", true).Sort("-created_at").Page(1, 20).All(ctx)

ids := good.Keys(posts, func(p Post) bson.ObjectID { return p.AuthorID })  // 1. distinct keys
authors, err := users.Where("_id", "in", ids).Select("_id", "name").All(ctx)  // 2. one query

byID := good.By(authors, func(u User) bson.ObjectID { return u.ID })       // 3. index and read
for i := range posts {
    posts[i].Author = byID[posts[i].AuthorID]
}
```

Two queries for any number of rows, and the second one is on screen: it takes a projection, another
condition, a sort, driver options — everything a query takes, because it is one. Nothing here knows
that a post has an author, which is what keeps this a batching helper rather than the relations
[limits](limits.md#not-included-on-purpose) rules out. The eager-loading half of an ORM without the
registry, the lazy load or the identity map.

`Keys` skips zero keys and duplicates, in first-seen order:

| Rows | `Keys(rows, p.AuthorID)` |
|---|---|
| `{2}, {1}, {2}` | `[2, 1]` — asked for once, order stable across runs |
| `{1}, {}, {2}` | `[1, 2]` — an unset reference is absent, not a key to look up |
| `{}, {}` or none | `[]` — never nil, and nothing to fetch |

An empty result is the caller's call, not a silent skip: `in` with no values is a legal query that
matches nothing, so returning early is a round trip saved rather than a correctness fix, and only the
caller knows whether the rest of the work still matters.

```go
if len(ids) == 0 {
    return posts, nil
}
```

`By` is for the side that holds one document per key — a belongs-to, or a one-to-one. Two rows
sharing a key means the last one wins, because a map has room for one and silently keeping either is
the wrong answer to a question about a one-to-many; that case is `ByAll`. A key that resolved to
nothing reads back as the zero value of `T`, which is what an unresolved reference should look like.

`ByAll` groups instead, for a has-many, where the foreign key is on the child:

```go
ids := good.Keys(posts, func(p Post) bson.ObjectID { return p.ID })
comments, err := comments.Where("post_id", "in", ids).Sort("created_at").All(ctx)

byPost := good.ByAll(comments, func(c Comment) bson.ObjectID { return c.PostID })
for i := range posts {
    posts[i].Comments = byPost[posts[i].ID]
}
```

Each group keeps the order the rows arrived in, so the child query's `Sort` is the order inside every
group. A key with no rows is absent rather than an empty slice, so the lookup is a nil slice — it
ranges and appends like an empty one, and JSON-encodes as `null`. Give the field
`json:"comments,omitempty"`, or `cmp.Or(group, []Comment{})` when the response must show `[]`, the
same choice [footgun #2](footguns.md#2-null-in-your-json-response) is about.

Both maps are non-nil, both functions are pure, and neither touches the database or the caller's
slice: they hand back a map, and the binding loop stays where you can see it.

## Inspectors

```go
q := users.Where("age", ">=", 18).Select("name").Sort("-created_at", "_id")

q.Filter()       // bson.M{"age": bson.M{"$gte": 18}}
q.Projection()   // bson.D{{Key: "name", Value: 1}}
q.SortDoc()      // bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: 1}}
q.Err()          // nil
```

All three hand back the query's **own** map or slice, not a copy. `Projection()` and `SortDoc()` are
ordered as written and `nil` until `Select`/`Omit`/`Sort` is called — no projection at all rather than
an empty document, which MongoDB would read as "include nothing but `_id`".

`good.NewQuery[User]()` builds a query with no collection, for unit tests as in
[footgun #6](footguns.md#6-a-filter-you-cannot-test-without-a-database). Terminal methods return
`ErrNoCollection` — a write terminal only after saying what is wrong with the query itself, so
`NewQuery` covers a write path too.

## Errors

Build errors are recorded, not returned, so the chain stays flat. They surface in the terminal method
and in `Err()`:

```go
users.Where("age", "bogus", 1).All(ctx)
// nil, good: Where("age", "bogus"): unknown operator "bogus"
```

| Sentinel | Cause |
|---|---|
| `good.ErrBadOperator` | `Where` got an operator this package does not know |
| `good.ErrBadPattern` | a string operator got a value that is not a string |
| `good.ErrBadExists` | the `exists` operator got a value that is not a bool |
| `good.ErrEmptyOr` | `AnyOf` got no filters, or one with nothing in it |
| `good.ErrEmptyField` | a field name was blank or only spaces |
| `good.ErrReservedField` | a field name began with `$` |
| `good.ErrBadID` | `ID` got a string that is not a 24-character hex `ObjectID` |
| `good.ErrMixedProjection` | `Select` and `Omit` were combined on one query |
| `good.ErrBadPaging` | a negative `Skip` or `Limit`, a `Page` argument below 1, or a page whose skip overflows |
| `good.ErrUnsortedPage` | `Page` was used on a query with no sort |
| `good.ErrEmptyUpdate` | an `Update` would write nothing, or an operator got no fields |
| `good.ErrBadUpdateOp` | `Op` got an operator name that does not begin with `$` |
| `good.ErrUnfilteredWrite` | a write terminal was reached with an empty filter |
| `good.ErrPagedWrite` | a write terminal was reached with a skip, a limit or a page |
| `good.ErrSortedDelete` | `DeleteOne` was reached on a sorted query |
| `good.ErrNoCollection` | a query from `NewQuery` reached a terminal method |
| `good.ErrNilCursor` | `Decode` was handed a nil cursor and no error |

Sentinels carry no `good: ` prefix of their own; the returned error is wrapped with one plus the call
that failed, so it reads as one sentence. If several build steps fail, the first is kept.

`One` returns the driver's own `mongo.ErrNoDocuments`, and an empty `InsertAll` the driver's
`mongo.ErrEmptySlice` — there is no new vocabulary for things the driver already names.
