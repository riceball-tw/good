# good

A fluent query builder for the official MongoDB Go driver v2 that stays out of the way.

`good` is not an ORM and not a wrapper. A `Collection` **embeds** `*mongo.Collection`, so every
native method is still there. A query compiles to an ordinary `bson.M` you can print. Every terminal
method forwards driver options. What it removes is the chore — cursor decoding, options structs, and
nested `bson.M` for operators.

```go
users := good.Coll[User](db.Collection("users"))

adults, err := users.
    Where("age", ">=", 18).
    Where("status", "=", "active").
    All(ctx) // []User
```

The surface documented below is the whole package. Every snippet under [The API](#the-api) is
compiled by `example_test.go`, so the documentation cannot silently drift from the code.

## Install

```
go get github.com/riceball-tw/good
```

```go
import "github.com/riceball-tw/good"
```

Requires Go 1.23 or newer and `go.mongodb.org/mongo-driver/v2`.

## Getting started

```go
package main

import (
    "context"
    "log"

    "go.mongodb.org/mongo-driver/v2/bson"
    "go.mongodb.org/mongo-driver/v2/mongo"
    "go.mongodb.org/mongo-driver/v2/mongo/options"

    "github.com/riceball-tw/good"
)

type User struct {
    ID    bson.ObjectID `bson:"_id,omitempty"`
    Name  string        `bson:"name"`
    Age   int           `bson:"age"`
    Email string        `bson:"email"`
}

func main() {
    ctx := context.Background()

    client, err := mongo.Connect(options.Client().ApplyURI("mongodb://localhost:27017"))
    if err != nil {
        log.Fatal(err)
    }
    defer client.Disconnect(ctx)

    // One line turns a driver collection into a typed one.
    users := good.Coll[User](client.Database("app").Collection("users"))

    if _, err := users.InsertAll(ctx, []User{
        {Name: "Ada", Age: 36, Email: "ada@example.com"},
        {Name: "Bob", Age: 17, Email: "bob@example.com"},
    }); err != nil {
        log.Fatal(err)
    }

    adults, err := users.Where("age", ">=", 18).All(ctx)
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("%d adults", len(adults))
}
```

## The API

### `Coll` — a typed collection

```go
users := good.Coll[User](db.Collection("users"))
```

`good.Collection[T]` embeds `*mongo.Collection`. `users.InsertOne`, `users.Indexes()`,
`users.Watch`, `users.Drop` — every driver method is untouched and available. The methods `good`
adds are only the ones that need to know about `T`.

Two ways to start a query:

```go
users.Query()                    // matches every document
users.Where("age", ">=", 18)     // shorthand for users.Query().Where(...)
```

### `Where` — conditions

Conditions are joined with AND:

```go
users.Where("age", ">=", 18).Where("status", "=", "active")
// {"age": {"$gte": 18}, "status": "active"}
```

Equality produces a bare value, exactly as you would have written the filter by hand — not
`{"$eq": ...}`.

| Operator | Aliases | Produces |
|---|---|---|
| `=` | `==`, `eq` | the value itself |
| `!=` | `<>`, `ne` | `$ne` |
| `>` | `gt` | `$gt` |
| `>=` | `gte` | `$gte` |
| `<` | `lt` | `$lt` |
| `<=` | `lte` | `$lte` |
| `in` | | `$in` |
| `nin` | `not in` | `$nin` |

Operator case and surrounding spaces are forgiven: `"  GTE "` is `>=`.

Field names are used exactly as given, so dotted paths reach into subdocuments:

```go
users.Where("address.city", "=", "Taipei")
// {"address.city": "Taipei"}
```

Two names are refused: one that is blank or only spaces (`good.ErrEmptyField`), and one beginning
with `$` (`good.ErrReservedField`). `$` names belong to the query language — a stored field spelled
that way cannot be matched by naming it, and `$and` is where the next section puts conditions that
cannot share a field document.

**An unknown operator is an error, never a fallback to equality.** A typo must not turn into a query
that quietly matches the wrong documents:

```go
q := users.Where("age", "bigger than", 18)
q.Err() // good: Where("age", "bigger than"): unknown operator "bigger than"
```

The error is also returned by the terminal method, so the chain stays flat — see
[Errors](#errors).

### Two conditions on one field

A range on a single field merges into one operator document, the way you would write it:

```go
users.Where("age", ">=", 18).Where("age", "<", 65)
// {"age": {"$gte": 18, "$lt": 65}}
```

When the two conditions cannot share a document — an equality, or the same operator twice — the
newcomer goes into a top-level `$and` instead of overwriting:

```go
users.Where("age", ">", 18).Where("age", ">", 21)
// {"age": {"$gt": 18}, "$and": [{"age": {"$gt": 21}}]}
```

Both mean what they read like. Nothing is dropped, which matters most when the two conditions are
added to one query by different layers of your code — middleware narrowing by tenant, then a handler
narrowing by age — so neither layer has to know what the other did.

### Reading

```go
all, err := users.Where("age", ">=", 18).All(ctx)  // []User, never nil
one, err := users.Where("email", "=", e).One(ctx)  // User
```

`One` returns the driver's own sentinel when nothing matched:

```go
u, err := users.Where("email", "=", email).One(ctx)
if errors.Is(err, mongo.ErrNoDocuments) {
    // not found
}
```

`All` never returns a nil slice, so an empty result encodes as `[]` rather than `null` in a JSON
response.

Both take driver options as trailing arguments, so anything `good` does not wrap is one argument
away:

```go
users.Query().All(ctx,
    options.Find().SetLimit(20).SetSort(bson.D{{Key: "name", Value: 1}}))
```

### Inserting

`InsertAll` inserts a typed slice. The driver's `InsertMany` takes `[]any`, which means copying the
slice at every call site; this does it once:

```go
res, err := users.InsertAll(ctx, []User{{Name: "Ada"}, {Name: "Bob"}})
```

An empty or nil slice is the driver's error, not this package's: `InsertMany` rejects it and
`errors.Is(err, mongo.ErrEmptySlice)` is how you check. Inserting nothing is not quietly reported as
success — if an empty batch is normal in your loop, skip the call.

### `Decode` — cursors into slices

For driver calls made directly on the embedded collection:

```go
cur, err := users.Find(ctx, bson.M{"name": "Eve"})
found, err := good.Decode[User](ctx, cur, err)
```

`Decode` takes the error from the call that produced the cursor, so there is no error check in
between, and it closes the cursor for you. The slice is never nil.

A nil cursor with no error is `good.ErrNilCursor`. The driver returns one or the other, never
neither, so that pairing is a caller mistake — reported, rather than read back as an empty match.

### `Filter` — see what you built

```go
f := users.Where("age", ">=", 18).Where("status", "=", "active").Filter()
// bson.M{"age": bson.M{"$gte": 18}, "status": "active"}
```

Log it, assert on it in a test, or hand it to a driver call directly. It is the query's own map, not
a copy.

### Errors

Building errors are recorded, not returned, so the chain stays flat. They surface in two places: the
terminal method, and `Err()`.

```go
users.Where("age", "bogus", 1).All(ctx)
// nil, good: Where("age", "bogus"): unknown operator "bogus"
```

Match them with `errors.Is`:

| Sentinel | Cause |
|---|---|
| `good.ErrBadOperator` | `Where` got an operator this package does not know |
| `good.ErrEmptyField` | a field name was blank or only spaces |
| `good.ErrReservedField` | a field name began with `$` |
| `good.ErrNoCollection` | a query from `NewQuery` reached a terminal method |
| `good.ErrNilCursor` | `Decode` was handed a nil cursor and no error |

Sentinels carry no `good: ` prefix of their own; the returned error is wrapped with one, plus the
call that failed, so a message reads as one sentence.

If several build steps fail, the first error is the one kept — it is usually the cause of the rest.

### Testing filters without a server

`NewQuery` builds a query with no collection attached. Chaining and `Filter()` work as usual, so the
filter your handler builds can be unit tested with no database at all:

```go
func TestSearchFilter(t *testing.T) {
    q := good.NewQuery[User]().Where("age", ">=", 18)

    want := bson.M{"age": bson.M{"$gte": 18}}
    if !reflect.DeepEqual(q.Filter(), want) {
        t.Errorf("got %v, want %v", q.Filter(), want)
    }
}
```

Running such a query returns `good.ErrNoCollection` rather than panicking.

## Side by side with the raw driver

Same task, same result, both columns. `coll` is a `*mongo.Collection`; `users` is
`good.Coll[User](coll)`.

### Getting a typed collection

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
coll := db.Collection("users")
// The document type lives in your head,
// and is repeated at every decode site.
</pre>
</td><td>
<pre lang="go">
users := good.Coll[User](db.Collection("users"))
// Stated once. Every read decodes into User.
</pre>
</td></tr>
</table>

### Inserting a typed slice

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
docs := []User{{Name: "Ada"}, {Name: "Bob"}}

anys := make([]any, len(docs))
for i := range docs {
    anys[i] = docs[i]
}
_, err := coll.InsertMany(ctx, anys)
</pre>
</td><td>
<pre lang="go">
_, err := users.InsertAll(ctx,
    []User{{Name: "Ada"}, {Name: "Bob"}})
</pre>
</td></tr>
</table>

`InsertMany` takes `[]any`, so the copy loop appears at every call site. `InsertAll` does it once,
inside the package.

### Finding many

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
cur, err := coll.Find(ctx,
    bson.M{"age": bson.M{"$gte": 18}})
if err != nil {
    return err
}
defer cur.Close(ctx)

adults := []User{}
if err := cur.All(ctx, &amp;adults); err != nil {
    return err
}
</pre>
</td><td>
<pre lang="go">
adults, err := users.Where("age", "&gt;=", 18).All(ctx)
if err != nil {
    return err
}
</pre>
</td></tr>
</table>

### Two conditions

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
filter := bson.M{
    "age":    bson.M{"$gte": 18},
    "status": "active",
}
</pre>
</td><td>
<pre lang="go">
q := users.
    Where("age", "&gt;=", 18).
    Where("status", "=", "active")
</pre>
</td></tr>
</table>

### Two conditions on the *same* field

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
// Both conditions must go in one document,
// so the code that adds the second has to
// know the first exists.
filter := bson.M{"age": bson.M{"$gte": 18}}

// Elsewhere — this silently replaces $gte:
filter["age"] = bson.M{"$lt": 65}
</pre>
</td><td>
<pre lang="go">
q := users.
    Where("age", "&gt;=", 18).
    Where("age", "&lt;", 65)

// {"age": {"$gte": 18, "$lt": 65}}
// Neither call needs to know about the other,
// and nothing is dropped.
</pre>
</td></tr>
</table>

This is the case that bites when one layer's conditions (tenant, permissions) meet another's on the
same query.

### A mistyped operator

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
// Missing $ — a legal filter that matches
// documents whose age equals the subdocument
// {gte: 18}. Nothing errors; you get zero rows.
coll.Find(ctx, bson.M{"age": bson.M{"gte": 18}})
</pre>
</td><td>
<pre lang="go">
q := users.Where("age", "gtee", 18)
q.Err()
// good: Where("age", "gtee"):
//   unknown operator "gtee"
</pre>
</td></tr>
</table>

### Finding one, and handling a miss

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
var u User
err := coll.FindOne(ctx,
    bson.M{"email": email}).Decode(&amp;u)
if errors.Is(err, mongo.ErrNoDocuments) {
    // not found
}
</pre>
</td><td>
<pre lang="go">
u, err := users.Where("email", "=", email).One(ctx)
if errors.Is(err, mongo.ErrNoDocuments) {
    // not found
}
</pre>
</td></tr>
</table>

The sentinel is the driver's own, deliberately: no new error vocabulary to learn for the most common
check in the package.

### An empty result in a JSON response

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
var out []User          // nil …
cur.All(ctx, &amp;out)      // … still nil on no match
json.Marshal(out)       // null

out := []User{}         // the fix, every time
</pre>
</td><td>
<pre lang="go">
out, err := users.Query().All(ctx)
json.Marshal(out)       // []
</pre>
</td></tr>
</table>

### Driver options

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
cur, err := coll.Find(ctx, filter,
    options.Find().SetLimit(20))
</pre>
</td><td>
<pre lang="go">
got, err := users.Query().All(ctx,
    options.Find().SetLimit(20))
</pre>
</td></tr>
</table>

Same options builders, same package. Nothing to relearn, and nothing `good` fails to wrap can block
you.

### Anything this package does not add

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
coll.Indexes().CreateOne(ctx, model)
coll.Watch(ctx, pipeline)
coll.Drop(ctx)
</pre>
</td><td>
<pre lang="go">
users.Indexes().CreateOne(ctx, model)
users.Watch(ctx, pipeline)
users.Drop(ctx)
</pre>
</td></tr>
</table>

Identical, because `Collection[T]` embeds `*mongo.Collection`. Adopting `good` costs no capability.

### Unit-testing the filter your handler builds

<table>
<tr><th>Raw driver</th><th><code>good</code></th></tr>
<tr valign="top"><td>
<pre lang="go">
// The filter is built inside the handler, so
// testing it means either exporting a
// buildFilter helper or standing up a server.
</pre>
</td><td>
<pre lang="go">
q := good.NewQuery[User]().Where("age", "&gt;=", 18)

want := bson.M{"age": bson.M{"$gte": 18}}
reflect.DeepEqual(q.Filter(), want) // true
</pre>
</td></tr>
</table>

### What that adds up to

| Task | Raw driver | `good` |
|---|---|---|
| Find many and decode | 10 lines, `defer Close`, two error checks | 1 line, one error check |
| Insert a typed slice | 5 lines, a copy loop per call site | 1 line |
| Range on one field | one shared `bson.M`, callers must coordinate | two independent `Where` calls |
| Mistyped operator | a filter that matches nothing, no error | build error naming the call |
| Empty result | `[]User{}` remembered at every call site | never nil |
| Options, indexes, watch | native | native, unchanged |

## Rules of the road

- **A query is mutable.** Chaining changes the query and returns the same one, like the driver's own
  options builders. So a `*Query` is one request's, not a reusable base: build it from the
  collection each time, and do not share one across goroutines. A `Collection` holds no per-query
  state and is safe to share.
- **Nothing is added behind your back.** No soft deletes, no default scopes, no automatic
  timestamps, no operator guessed from a typo.
- **Caller options win.** Driver options you pass to a terminal method are applied last.
- **The driver is never hidden.** The collection is embedded, the filter is readable `bson.M`, and
  the escape hatch is always one method away.

Indexes, transactions and change streams need no wrapper here — they are already on the embedded
driver collection.

## Development

```
make test              # unit tests (integration tests skip themselves)
make mongo-up          # a mongo:8 container on :27017
make test-integration  # everything, against that server
make mongo-down
make vet
```

Integration tests run only when `GOOD_TEST_URI` is set.

## License

MIT
