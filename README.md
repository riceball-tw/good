# Goo Driver

> Better DX on top of the official MongoDB Go driver v2. Same driver, fewer footguns. With fluent builder pattern like API

```go
// Official MongoDB Go driver
cur, err := coll.Find(ctx, bson.M{"age": bson.M{"$gte": 18}, "status": "active"})
if err != nil {
    return err
}
defer cur.Close(ctx)
adults := []User{}
if err := cur.All(ctx, &adults); err != nil {
    return err
}

// Goo Driver
adults, err := users.Where("age", ">=", 18).Where("status", "=", "active").All(ctx)
```

## Common footguns (And how goo avoids them)

### 1. The missing `$` that returns zero rows, silently

```go
// Should be coll.Find(ctx, bson.M{"age": bson.M{"$gte": 18}})
// no error. no rows. ever.
coll.Find(ctx, bson.M{"age": bson.M{"gte": 18}})
```

A filter document whose keys are not operators is an *exact subdocument match*. This query looks for
users whose `age` field literally equals `{gte: 18}`. Mongo accepts it, the driver accepts it, your
tests pass if the fixture happens to be empty, and the endpoint returns `[]` in production.

`good` has one place operators can be spelled, and an unknown one is an error — never a fallback to
equality:

```go
q := users.Where("age", "gtee", 18)
q.Err() // good: Where("age", "gtee"): unknown operator "gtee"
```

The same error comes back from the terminal method(like `Find` or `FindOne`...), so you cannot run the query by forgetting to
check.

### 2. `null` in your JSON response

```go
var out []User
cur.All(ctx, &out)     // no match → out is still nil
json.Marshal(out)      // "null", not "[]"
```

Every frontend that does `data.map(...)` breaks on this. The fix is `out := []User{}` — remembered at
every single call site, forever, by everyone on the team.

```go
out, err := users.Query().All(ctx)
json.Marshal(out)      // "[]"
```

`All` and `Decode` never return a nil slice. There is no call site to remember.

### 3. Two layers, one field, one condition silently gone

Your middleware narrows a query by tenant. Your handler narrows it by age. They meet on a `bson.M`:

```go
filter := bson.M{"age": bson.M{"$gte": 18}}   // set by one layer

filter["age"] = bson.M{"$lt": 65}             // set by another. $gte is gone.
```

No error, no panic, a working query that returns the wrong rows. Avoiding it means every layer has to
know what every other layer already put in the map.

```go
users.Where("age", ">=", 18).Where("age", "<", 65)
// {"age": {"$gte": 18, "$lt": 65}}
```

Conditions that can share an operator document do. Conditions that cannot — an equality, or the same
operator twice — go into a top-level `$and`:

```go
users.Where("age", ">", 18).Where("age", ">", 21)
// {"age": {"$gt": 18}, "$and": [{"age": {"$gt": 21}}]}
```

Both read as what they mean. **Nothing is ever dropped**, and no layer needs to know about the others.
This is the one that matters most in a codebase with permission scoping.

### 4. Six lines just to decode one query result

Right now, every time you read from the database, you write the same six steps: find the data, check for an error, remember to close the cursor later, allocate memory, read the data in, check for errors again.

That's six lines of boilerplate for what is really just "get me this one thing." And it repeats everywhere in the code. Worse, if you ever forget to write `defer cur.Close(ctx), nothing breaks right away — but under real traffic, those unclosed cursors pile up and eventually cause problems.

```go
adults, err := users.Where("age", ">=", 18).All(ctx)
```

One line. One error check. The cursor gets closed automatically — you don't have to think about it.
If you're using the raw driver instead of the query builder, it's still simple:

```go
cur, err := users.Find(ctx, bson.M{"name": "Eve"})
found, err := good.Decode[User](ctx, cur, err)   // pass the error straight in, no extra check needed
```

### 5. The `[]any` copy loop, at every insert site

In Mongo driver v1 `InsertMany` takes `[]any`, and Go will not convert `[]User` to it, so you gotta convert it manually:

```go
docs := []User{{Name: "Ada"}, {Name: "Bob"}}
anys := make([]any, len(docs))
for i := range docs {
    anys[i] = docs[i]
}
_, err := coll.InsertMany(ctx, anys)
```

In Goo Driver, the loop is written once, inside the package, instead of once per call site.

```go
_, err := users.InsertAll(ctx, []User{{Name: "Ada"}, {Name: "Bob"}})
```

### 6. A filter you cannot test without a database

The filter your handler builds inline is the part most likely to be wrong. Testing it means exporting
a buildFilter helper you wouldn't otherwise need, or spinning up a Mongo container just to assert on
rows instead of the query itself.

```go
func TestSearchFilter(t *testing.T) {
    q := good.NewQuery[User]().Where("age", ">=", 18).Where("status", "=", "active")

    want := bson.M{"age": bson.M{"$gte": 18}, "status": "active"}
    if !reflect.DeepEqual(q.Filter(), want) {
        t.Errorf("got %v, want %v", q.Filter(), want)
    }
}
```

No server, no container, no mock. `NewQuery` builds a collection-less query; `Filter()` hands back the
`bson.M` and `Projection()` the `bson.D`. Running it returns `ErrNoCollection` instead of panicking.

### 7. The field you forgot to leave out

The commonest way a password hash reaches a JSON response is not an injection. It is a `struct` that
has one and a read that asked for everything:

```go
var out []User
cur.All(ctx, &out)     // password_hash and internal_note came back too
```

Projections are a driver option, several lines away from the query, so they are the part that gets
skipped. Here they are part of the query:

```go
users.Query().Omit("password_hash", "internal_note").All(ctx)
// projection {"password_hash": 0, "internal_note": 0}

users.Query().Select("name", "email").All(ctx)
// projection {"name": 1, "email": 1}
```

### 8. A projection the server rejects on the first real request

MongoDB will not take a projection that both includes and excludes fields — `_id` is the one
exception. The driver does not check:

```go
coll.Find(ctx, filter, options.Find().SetProjection(bson.M{
    "name":     1,
    "password": 0,
}))
// server: "Cannot do exclusion on field password in inclusion projection"
```

Nothing catches it until a request runs, which means a test suite with no server does not catch it at
all. `good` refuses it where the mistake was made:

```go
users.Query().Select("name").Omit("password")
// good: Omit("password"): cannot mix Select and Omit in one projection
```

Both directions error. The one exception MongoDB allows is the one exception this allows:

```go
users.Query().Select("name", "_id").Omit("_id")   // fine: {"name": 1, "_id": 0}
```

### 9. The two-key sort that changes its mind between runs

A sort document is *ordered*: the first key is the primary sort, the second breaks its ties. A `bson.M`
has no order, and Go randomises map iteration:

```go
options.Find().SetSort(bson.M{"created_at": -1, "_id": 1})
// sometimes sorts by created_at, sometimes by _id first
```

No error, no warning — it compiles, it runs, and the primary key differs from one execution to the
next. The fix is `bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: 1}}`, five words of
ceremony per key, which is why the `bson.M` keeps getting written instead.

```go
users.Query().Sort("-created_at", "_id")
// sort {"created_at": -1, "_id": 1}, in that order, every run
```

A leading `-` is descending. The order you name the keys is the order they are sorted by, because a
list of strings has one.

### 10. Page 2 that shows you row 19 again

```go
skip := (page - 1) * perPage             // page 0 → skip -20
opt := options.Find().SetSkip(skip).SetLimit(perPage)
coll.Find(ctx, filter, opt)              // and no sort at all
```

Three bugs live here, and the driver takes all three. `page` arriving as `0` from an unvalidated query
string sends a negative skip. The arithmetic is retyped at every endpoint that pages. And with no sort,
[MongoDB promises nothing][skip] about the order documents come back in, so "page 2" is not the second
page of anything: a document can appear twice, or never, between two requests.

```go
users.Query().Sort("-created_at", "_id").Page(2, 20)   // skip 20, limit 20

users.Query().Page(2, 20)      // good: Page(2, 20): paging needs a sort
users.Query().Sort("_id").Page(0, 20)  // good: Page(0, 20): paging value out of range
```

`Page` is 1-based, refuses either argument below 1, and refuses to page a query with no sort at all.
Sort on something unique — `_id` as a tiebreaker after the key you care about — or ties still shift
under concurrent writes.

[skip]: https://www.mongodb.com/docs/manual/reference/method/cursor.skip/

### 11. The id from the URL that never matches anything

```go
id := r.PathValue("id")                     // string
coll.FindOne(ctx, bson.M{"_id": id})        // mongo.ErrNoDocuments, always
```

Every id that reaches a handler is a string, and the `_id` in the collection is an `ObjectID`. MongoDB
[compares types before values][cmp], so those two are never equal. The filter is legal, the server runs
it, and the answer is no documents — the same answer as an id that does not exist, which is why this one
gets debugged in the wrong place: the document is right there in Compass.

Writing the conversion is four lines, in every handler that takes an id, and the shortcut people reach
for is worse than the bug:

```go
oid, _ := bson.ObjectIDFromHex(idParam)     // fails → zero ObjectID
coll.FindOne(ctx, bson.M{"_id": oid})       // legal filter, matches nothing
```

```go
u, err := users.Query().ID(idParam).One(ctx)

users.Query().ID(42)         // {"_id": 42} — other key types are used as given
users.Query().ID("user-42")  // good: ID("user-42"): not a 24-character hex ObjectID; for a string _id use Where("_id", "=", id)
```

A string must be a hex `ObjectID`, so a malformed id is a build error before the request leaves, not a
query that quietly matches nothing. `good` does not guess from the shape of the string: a collection
whose `_id` really is a string uses `Where("_id", "=", id)`, which is explicit and cannot be wrong.

[cmp]: https://www.mongodb.com/docs/manual/reference/bson-type-comparison-order/

### 12. The partial update that wiped the document

```go
coll.ReplaceOne(ctx, bson.M{"_id": oid}, User{Name: "Ada"})
// email, age, created_at: gone, or written as zero values
```

`UpdateOne` and `ReplaceOne` take the same arguments and mean opposite things. Handing a half-filled
struct to the wrong one is legal, runs, reports one modified document, and eats every field the struct
did not carry. The driver will catch a *missing* `$set` — an update document whose first key has no `$`
is rejected — but it cannot catch a replacement you meant as a partial change.

```go
users.Query().ID(id).UpdateOne(ctx, good.Set(bson.M{"name": "Ada"}))  // touches name
users.Query().ID(id).Replace(ctx, u)                                  // replaces the document
```

Two names, no shared spelling, and `Replace`'s doc comment says what it drops.

### 13. `$set` built from a request, `{}` at runtime

The PATCH handler everybody writes:

```go
set := bson.M{}
if req.Name  != nil { set["name"]  = *req.Name }
if req.Email != nil { set["email"] = *req.Email }
coll.UpdateOne(ctx, bson.M{"_id": oid}, bson.M{"$set": set})
```

Every field nil and the update is `{"$set": {}}`. Verified against mongo:8: the server takes it,
matches the document, modifies nothing, and returns **no error** — so the handler answers "saved"
having saved nothing.

The array version is worse, because it corrupts rather than does nothing:

```go
bson.M{"$push": bson.M{"tags": []string{"a", "b"}}}                       // ONE element: ["a","b"]
bson.M{"$push": bson.M{"tags": bson.M{"$each": []string{"a", "b"}}}}      // two elements
```

Both legal, both silent, four levels of braces apart.

```go
u := good.Set(fields)              // fields empty → good: Set: update has nothing to write
good.Push("tags", "a", "b")        // two elements
good.Push("tags", "a").Push("tags", "b")  // still two: pushes add up, they do not overwrite
```

An update that would write nothing is refused where the mistake was made, and `$each` is not something
you have to remember. `$unset`'s ignored placeholder value and `$pop`'s backwards `-1` are gone the
same way: `Unset("nickname")`, `PopFirst("queue")`.

### 14. The `Limit(10)` your delete ignored

```go
coll.DeleteMany(ctx, bson.M{"status": "stale"})   // there is no limit to set
```

No write command takes a skip or a limit, and no sort except on `updateOne` and `replaceOne`. A query
builder that carries those options into a write has to either honour them or drop them, and dropping
them quietly is how "delete ten" deletes a million:

```go
users.Where("status", "=", "stale").Limit(10).Delete(ctx)
// good: Delete: skip and limit do not apply to a write

users.Where("status", "=", "stale").Sort("-age").DeleteOne(ctx)
// good: DeleteOne: DeleteOne takes no sort   (it would have deleted an arbitrary one)

users.Query().Delete(ctx)
// good: Delete: write with no filter would match every document
```

Three refusals, all at build time, none of them a capability lost: emptying a collection is
`users.DeleteMany(ctx, bson.M{})` on the embedded driver collection, where you have to mean it.

### 15. The count that counted the wrong thing, and the yes/no that cost a full scan

The driver has two counting calls, and the fast one takes no filter at all:

```go
n, err := coll.CountDocuments(ctx, bson.M{"status": "active"})   // accurate
n, err := coll.EstimatedDocumentCount(ctx)                       // fast — and no filter parameter
```

So the mistake is not forgetting the filter, it is believing you passed one: the dashboard shows a
plausible number that happens to be every document in the collection.

The other one is existence. Written as a count, the server has to visit every match to answer one bit:

```go
n, err := coll.CountDocuments(ctx, bson.M{"email": e})
if n > 0 { ... }                                     // 500k matches, 500k visited, one bit returned
```

Written correctly it stops at the first hit, and costs a projection plus a three-way error triage —
which is where it goes wrong. `mongo.ErrNoDocuments` returned as an error makes "no such user" a 500;
`err == nil` read as the whole answer turns an unreachable server into a clean business answer, and
"this email is free" is a bad thing to invent.

```go
n, err := users.Where("status", "=", "active").Count(ctx)   // filter is already on the query
ok, err := users.Where("email", "=", e).Exists(ctx)         // _id only, stops at the first hit
```

`Exists` returns `(false, nil)` for nothing matched and passes every other error up as it is.

### 16. The search box that was a program

A name search is one line, and the line is a regular expression built from whatever was typed:

```go
coll.Find(ctx, bson.M{"name": bson.M{"$regex": term, "$options": "i"}})
```

Type `C(` into that box and the server answers `Regular expression is invalid: missing closing
parenthesis` — a 500 from a search. Type `.*` and everything matches. Type `C++` and it works, quietly
meaning something else: a run of `C`s, so the results include every `Cleo` in the collection. Same box,
same handler, working as designed.

None of that is the driver's fault. `$regex` takes a pattern, and a search term is not a pattern until
someone quotes it — and the quoting is the part that gets skipped, because the unquoted version works
for every term without punctuation in it, which is most of them in testing.

```go
users.Where("name", "contains", term)   // quoted, case-insensitive, safe to build from input
users.Where("name", "regex", pat)       // raw, yours, never from input
```

Both are here, and they are spelled differently on purpose. `contains`, `starts with`, `ends with` and
`like` quote what you give them; `regex` adds nothing at all, not even the `i` flag, so the pattern is
only ever the one you wrote.

### 17. The second `$or` that erased the first

A list endpoint builds its filter in pieces. The handler adds what the caller is allowed to see, then the
search box adds what they asked for:

```go
filter := bson.M{"tenant": tenantID}
filter["$or"] = []any{bson.M{"owner": me}, bson.M{"shared": true}}   // what I may see
...
filter["$or"] = []any{bson.M{"name": term}, bson.M{"email": term}}   // what I searched for
```

One key, so the second assignment is the only one left. The query still runs, still returns rows, still
looks filtered — it is a tenant-wide search with the permission clause gone. Nothing about the shape of the
code says a condition was dropped, and no test that checks "search finds Ada" notices.

`$and` is the only place a second `$or` can go, and putting it there is a line nobody writes because
`filter["$or"] = ...` already looked like it worked.

```go
q.Or(bson.M{"owner": me}, bson.M{"shared": true}).
	Or(bson.M{"name": term}, bson.M{"email": term})
// (owner or shared) and (name or email) — both in force
```

Same for `Raw` and for repeated conditions on one field: merging is what this package does with a
collision, and dropping one is what it never does.

### 18. The `$exists` that was a string

A filter built from query parameters, and the parameter is `?has_email=false`:

```go
coll.Find(ctx, bson.M{"email": bson.M{"$exists": r.URL.Query().Get("has_email")}})
```

`$exists` takes a bool, and MongoDB takes what you gave it and reads it for truthiness — in BSON terms,
not Go's or JavaScript's. Measured against mongo:8, `{"$exists": "false"}` and `{"$exists": ""}` both match
the documents that **have** the field, exactly as `true` does. So the query answers the opposite question,
with no error from the server, no error from the driver, and a plausible number of rows.

It is the one operator value worth checking at build time, because it is the one the server is happy to
misread:

```go
users.Where("email", "exists", false)     // {"$exists": false}
users.Where("email", "exists", "false")   // ErrBadExists, before it leaves the process
users.Where("email", "$exists", 1)        // the truthiness rule, spelled out on purpose
```

The other array and meta operators need no check: `{"$size": "1"}` comes back as `Failed to parse $size.
Expected a number`, and a build-time refusal would only repeat it.

## "Why not just use the driver?"

Goo Driver IS MongoDB Go driver extended with a fluent builder API. You are. That is the point of the design, and it is what separates this from an ORM:

| The usual worry | Here |
|---|---|
| A wrapper hides driver features | `Collection[T]` **embeds** `*mongo.Collection`. `users.Indexes()`, `users.Watch()`, `users.BulkWrite()`, `users.Drop()` — all present, unchanged. |
| I lose driver options | Every terminal method takes them: `users.Query().All(ctx, options.Find().SetLimit(20))`. Same builders, same package. Yours are applied last, so they win. |
| I can't see the query it sent | `q.Filter()` is the `bson.M`. Print it, log it, assert on it, or pass it to any driver call. |
| It does things behind my back | No soft deletes, no default scopes, no automatic timestamps, no operator guessed from a typo, no reflection, no struct tag magic. |
| New error vocabulary to learn | `One` returns the driver's own `mongo.ErrNoDocuments`. Empty insert returns the driver's `mongo.ErrEmptySlice`. |
| Ripping it out later | `Filter()` gives you the `bson.M` and the embedded collection gives you the calls. Removal is mechanical, not a rewrite. |
| Another dependency tree | One require: the driver you already have. Nothing else. |

Adopting it is one line per collection, and it composes with driver code you have already written:

```go
users := good.Coll[User](db.Collection("users"))
```

Everything not on the list above is still yours to write however you like.

---

## Install

```
go get github.com/riceball-tw/good
```

Requires Go 1.23 or newer and `go.mongodb.org/mongo-driver/v2`.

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

---

## The whole API

That heading is literal. This is all of it — two types, one builder, and the sentinel errors listed at the
end — and every snippet below has a compiled counterpart in `example_test.go`, so the documentation cannot
silently drift from the code.

### `Coll` — a typed collection

```go
users := good.Coll[User](db.Collection("users"))

users.Query()                    // a query matching every document
users.Where("age", ">=", 18)     // shorthand for users.Query().Where(...)
```

### `Where` — conditions, joined with AND

```go
users.Where("age", ">=", 18).Where("status", "=", "active")
// {"age": {"$gte": 18}, "status": "active"}
```

Equality produces a bare value, exactly as you would have written it by hand — not `{"$eq": ...}`.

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
| `all` | | `$all` |
| `size` | | `$size` |
| `exists` | | `$exists`, and it takes a bool |
| `type` | | `$type` |
| `mod` | | `$mod` |
| `elemMatch` | `elem match` | `$elemMatch` |
| `contains` | | `$regex` + `$options: "i"`, quoted |
| `starts with` | `startswith` | the same, anchored with `^` |
| `ends with` | `endswith` | the same, anchored with `$` |
| `like` | | the same, from an SQL `LIKE` pattern |
| `regex` | | `$regex`, raw |

Operator case and surrounding spaces are forgiven: `"  GTE "` is `>=`. A **word** not on this table is an
error. A name starting with `$` is not checked at all and goes to the server as spelled, which is how an
operator this package has never heard of still works:

```go
users.Where("loc", "$near", bson.M{"$geometry": p})
users.Where("age", "$not", bson.M{"$gt": 5})        // $not is a field operator
users.Where("loc", "$near", p).Where("loc", "$maxDistance", 500)   // one field document
```

The case is kept, because the server's names are camelCase and it rejects the rest — `$elemmatch` is
`unknown operator: $elemmatch` — and a typo in one is the server's error rather than the chain's. That is
the trade the `$` makes: a word is yours to spell from the table, a `$`-name is yours to get right.

The array and meta operators pass their value through, since a wrong one comes back named:
`{"$size": "1"}` is `Failed to parse $size. Expected a number`. `exists` is the exception, and takes a
bool:

```go
users.Where("email", "exists", false)     // {"email": {"$exists": false}}
users.Where("email", "exists", "false")   // ErrBadExists
```

Bug #18 below is why.

The four quoting operators are the ones a search box can reach. Every regular-expression
metacharacter in the value is a literal, and the match ignores case:

```go
users.Where("name", "contains", "C++")        // {"$regex": "C\\+\\+", "$options": "i"}
users.Where("name", "starts with", "Ada")     // {"$regex": "^Ada", "$options": "i"}
users.Where("email", "ends with", ".org")     // {"$regex": "\\.org$", "$options": "i"}
users.Where("name", "like", "%bo_b%")         // {"$regex": "^.*bo.b.*$", "$options": "i"}
```

`like` takes the SQL pattern: `%` is any run of characters, `_` is any single one, everything else is
a literal, and it is anchored at both ends — so `like("ada")` is an exact match, not a substring
search. A literal `%` has no `like` spelling; that search is `contains("50%")`.

They take a string, and a named string type counts. Anything else is `ErrBadPattern` rather than the
`fmt.Sprint` of itself, which would be quoted and searched for: a `bson.M` handed to `contains` would
look for the literal `map[$gt:3]`, a filter that runs and matches nothing. A number meant as text is
`fmt.Sprint` at the call site, where you can see it.

An empty pattern is not an error and is not "no condition" — every string contains the empty string,
so it matches every document whose field is a string. A blank search box is worth checking for before
you build a filter out of it.

The cost is that a quoted pattern cannot use an index the way a prefix can, except `starts with`,
which anchors at the front and therefore can. `contains` on a large collection is a scan; MongoDB's
text index or Atlas Search is the answer for that, and neither is what this operator is.

`regex` is the escape hatch and is passed through exactly as given, with nothing added — which is what
makes `bson.Regex` the way to ask for flags, since the server rejects one beside an `$options` key:

```go
users.Where("name", "regex", "^a.*z$")                                  // {"$regex": "^a.*z$"}
users.Where("name", "regex", bson.Regex{Pattern: "^a", Options: "i"})   // flags, on purpose
```

Never hand `regex` a value from outside the program. An unquoted pattern means whatever its
metacharacters say — `"C++"` is a run of `C`s, so it finds `Cleo` — and one the server cannot compile,
like `"C("`, is an error from the query rather than a search that found nothing.

Field names are used exactly as given, so dotted paths reach into subdocuments:

```go
users.Where("address.city", "=", "Taipei")
// {"address.city": "Taipei"}
```

Two names are refused: blank or all-spaces (`ErrEmptyField`), and anything starting with `$`
(`ErrReservedField`) — those belong to the query language, and `$and` in particular is where merged
conditions go.

### `Or` — any one of these, and the rest of the query

```go
users.Where("status", "=", "active").Or(
	bson.M{"role": "admin"},
	bson.M{"role": "owner"},
)
// {"status": "active", "$or": [{"role": "admin"}, {"role": "owner"}]}
```

A branch is a filter document, so another query's `Filter()` is a branch, and nothing inside one is
checked — it is `Raw`'s escape hatch one branch at a time.

Called twice it **composes**, it does not overwrite:

```go
users.Query().
	Or(bson.M{"role": "admin"}, bson.M{"role": "owner"}).
	Or(bson.M{"region": "eu"}, bson.M{"region": "us"})
// (admin or owner) and (eu or us)
```

The second `$or` cannot share the key, so it goes under `$and` and both are in force. Bug #17 below is the
version of that which loses one.

No branches, or an empty branch among them, is `ErrEmptyOr` — both are what a branch list built from a
request looks like when the request carried nothing, and neither means what it appears to. The server
rejects an empty `$or` outright; a branch of `{}` matches **every** document, so the query meant to narrow
returns the whole collection, and it still counts as filtered for `ErrUnfilteredWrite`.

There is no `And`, `Nor` or `Not`. `Where` already ANDs, `$not` is a field operator and arrives through the
`$`-passthrough, and `$nor` is a `Raw` away — none of them would be a second way to say something, and all
three would be a second way to spell it.

### `Raw` — a hand-written filter, joined with AND

```go
users.Where("status", "=", "active").
	Raw(bson.M{"$expr": bson.M{"$gt": []any{"$spent", "$budget"}}})

users.Query().Raw(bson.M{"loc": bson.M{"$nearSphere": p, "$maxDistance": 500}})
users.Query().Raw(bson.M{"$nor": []any{bson.M{"role": "admin"}}})
```

Nothing in it is checked. Field names, operator names and values are yours, which is what makes it the
hatch rather than a second `Where`: the blank and `$`-prefixed names `Where` refuses are yours to write
here.

Each key is **merged**, so nothing is replaced — a field this query already has a condition on keeps both,
sharing an operator document when it can and going under `$and` when it cannot:

```go
users.Where("age", ">=", 18).Raw(bson.M{"age": bson.M{"$lt": 65}})
// {"age": {"$gte": 18, "$lt": 65}}
```

Keys are merged in sorted order, so the filter comes out the same every run — Go randomises map iteration,
and two keys that both fall to `$and` would otherwise land there in either order.

### `ID` — one document by its `_id`

```go
users.Query().ID("507f1f77bcf86cd799439011")
// {"_id": ObjectID("507f1f77bcf86cd799439011")}

users.Query().ID(42)          // {"_id": 42}
users.Query().ID(someOID)     // {"_id": ObjectID(...)}
```

A **string** must be a 24-character hex `ObjectID`, and becomes one — that is the id a URL or a JSON body
carries. **Any other type** is used as given, so integer, UUID and custom key types keep working. A named
string type (`type Key string`) counts as another type: only a plain string is converted.

A string that is not a hex `ObjectID` is `ErrBadID`, not a literal match:

```go
users.Query().ID("user-42").One(ctx)
// good: ID("user-42"): not a 24-character hex ObjectID; for a string _id use Where("_id", "=", id)

users.Where("_id", "=", "user-42").One(ctx)   // what a string _id wants
```

`ID` is a builder, not a terminal — it composes with everything else, and calling it twice puts the
second id in `$and` like any other repeated equality, giving a filter that matches nothing rather than a
silently chosen winner.

### `Select` and `Omit` — which fields come back

```go
users.Where("age", ">=", 18).Select("name", "email")   // {"name": 1, "email": 1}
users.Query().Omit("password_hash")                    // {"password_hash": 0}
```

`Select` names the fields you want; `_id` comes back anyway unless you `Omit` it. `Omit` names the
fields you do not want and leaves the rest alone. Both take any number of fields, both keep the order
you named them in, and naming a field twice sets it once — the last call for that field wins, since a
projection document with a repeated key is one the server rejects.

Mixing the two is `ErrMixedProjection`, in either order, because MongoDB rejects such a projection at
query time. `Omit("_id")` is its one exception, and this package's one exception:

```go
users.Query().Select("name").Omit("_id")     // fine: {"name": 1, "_id": 0}
users.Query().Select("name").Omit("email")   // ErrMixedProjection
users.Query().Omit("email").Select("name")   // ErrMixedProjection
```

Field names follow the same rules as in `Where`: used exactly as given, so `Select("address.city")`
and the positional `Select("tags.$")` work, while blank (`ErrEmptyField`) and `$`-prefixed
(`ErrReservedField`) names are refused.

### `Sort` — which order they come back in

```go
users.Query().Sort("-created_at", "_id")
// sort {"created_at": -1, "_id": 1}
```

A leading `-` is descending, `+` or nothing ascending. The keys are sorted by in the order you name
them, so the first is the primary sort — which is the reason for the string spec: a `bson.M` would give
the driver a different primary key every run.

Naming a key twice sets it once, in the position it was first named, so `Sort("a", "b").Sort("-a")` is
`{a: -1, b: 1}` and the primary sort does not move.

A spec with no field name left — `""`, `"-"`, `"+"` — is `ErrEmptyField`, because an empty sort
document means no sorting at all while reading as though sorting was set. A `$`-prefixed name is
`ErrReservedField`, which rules out `$natural`; pass that as a driver option, which wins anyway.

### `Skip`, `Limit` and `Page` — how many, from where

```go
users.Query().Sort("name").Skip(10).Limit(20)
users.Query().Sort("-created_at", "_id").Page(2, 20)   // skip 20, limit 20
```

`Page` is 1-based. Either argument below 1 is `ErrBadPaging` — a page of `0` is refused rather than
read as the first page, since it usually means an unvalidated query string reached the call — and a
negative `Skip` or `Limit` is the same error. Zero means unset for both, which is what the driver
already reads a limit of 0 as.

A page so far out that `(page-1)*perPage` does not fit in an `int64` is the same error. The
multiplication wraps around, and a wrap that lands on a positive skip would answer page `1<<62` with
page 1 and no error — the same unvalidated query string, one refusal further out.

```go
users.Query().Sort("_id").Page(1<<62+1, 4)   // good: Page(4611686018427387905, 4): paging value out of range
```

Paging a query with no sort is `ErrUnsortedPage`. `Sort` may come before or after `Page`; the check
runs at the terminal method.

```go
users.Query().Page(2, 20)              // ErrUnsortedPage
users.Query().Sort("_id").Page(2, 20)  // fine
```

Sort on something unique. `_id` is the easy choice, as a tiebreaker after the key you actually care
about: [the manual's warning][skip] is that documents inside a run of tied values come back in no fixed
order, so one can appear on two pages, or on none, while the collection is being written to.

Two more things the manual says, worth repeating here. A skip makes the server scan and discard
everything before it, so it gets slower as the page number grows. And the [recommended alternative][skip]
for deep paging is a range query on a unique key, which needs nothing this package does not already
have:

```go
// Offset paging: fine for a few pages, and it can jump straight to page 40.
page, err := users.Query().Sort("-created_at", "_id").Page(2, 20).All(ctx)

// Cursor paging: no skip at all, so page 40 costs what page 1 costs. Each
// request carries the last _id it saw instead of a page number.
page, err := users.Query().Where("_id", ">", lastID).Sort("_id").Limit(20).All(ctx)
```

That is the whole of it, which is why there is no `After()` and no page-token type: cursor paging is
`Where` plus `Sort` plus `Limit`.

A compound cursor is the case where the sort key is not unique on its own, so the boundary is "a smaller
`created_at`, **or** the same one and a bigger `_id`". That is an OR, and `Or` is where it lives:

```go
page, err := users.Query().
	Or(
		bson.M{"created_at": bson.M{"$lt": last.CreatedAt}},
		bson.M{"created_at": last.CreatedAt, "_id": bson.M{"$gt": last.ID}},
	).
	Sort("-created_at", "_id").
	Limit(20).
	All(ctx)
```

Still no helper for it: the shape depends on how many keys the sort has and which way each one goes, and
a helper would have to be told all of that anyway. `TestIntegrationCompoundCursorPageWalksEveryDocumentOnce`
walks a collection with ties in it this way, so the recipe is checked rather than just written down.

### Reading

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

### `Count` and `Exists` — how many, and whether any

```go
n, err := users.Where("status", "=", "active").Count(ctx)   // int64
ok, err := users.Where("email", "=", e).Exists(ctx)         // bool
```

`Count` honours the skip and the limit, so a count and the page it belongs to agree. The total a pager
needs is the count of the query before it was paged — or with the paging set back to zero, which is the
same as never having called it:

```go
q := users.Where("status", "=", "active").Sort("-created_at", "_id")

total, err := q.Count(ctx)              // every match
page, err := q.Page(2, 20).All(ctx)
total, err = q.Skip(0).Limit(0).Count(ctx)   // asked in the other order
```

It ignores the sort and the projection, because the count command takes neither. It is the accurate
count, including for an empty filter, so it costs a pass over the matches; the O(1) approximation is
`users.EstimatedDocumentCount(ctx)` on the embedded driver collection, and it takes no filter.

`Exists` asks for one document and only its `_id`, so the server stops at the first hit. It ignores the
paging as well, and answers the same question on a paged query as on the query it was paged from — a
`bool` has nowhere to put "on this page", and one that answered `false` for page 5 of something with 50
matches would read as "no such thing". Ask a number for that:

```go
anyAtAll, err := q.Exists(ctx)
onThisPage, err := q.Page(5, 20).Count(ctx)   // > 0
```

Nothing matched is `(false, nil)`. Every other error comes back as it is, so an unreachable server is
never reported as "nothing matched". An unsorted `Page` is still `ErrUnsortedPage` on both, paging
ignored or not: the mistake is the `Page` call, not the terminal that follows it.

### Writing

```go
u := good.Set(bson.M{"status": "active"}).Inc("version", 1).CurrentDate("updated_at")

res, err := users.Where("status", "=", "trial").Update(ctx, u)     // every match
res, err := users.Query().ID(id).UpdateOne(ctx, u)                 // one match
res, err := users.Where("day", "=", d).Upsert(ctx, u)              // update or insert
res, err := users.Query().ID(id).Replace(ctx, doc)                 // whole document
res, err := users.Where("age", "<", 0).Delete(ctx)                 // every match
res, err := users.Where("age", "<", 0).DeleteOne(ctx)              // one match
```

`res.MatchedCount` is the count that answers "was it there". An update that sets a field to the value
already stored matches a document and modifies none, so reading `ModifiedCount` as "found" is a 404
waiting to happen.

The update is an `any`, so nothing here has to know about the operator you need:

```go
users.Query().ID(id).UpdateOne(ctx, bson.M{"$set": bson.M{"name": "Ada"}})   // hand-written
users.Query().ID(id).UpdateOne(ctx, mongo.Pipeline{...})                     // or a pipeline
```

**The `Update` builder.** The zero value is ready to use, and every method returns it, so calls chain:

| Method | Operator |
|---|---|
| `Set`, `SetOnInsert`, `Unset` | `$set`, `$setOnInsert`, `$unset` |
| `Inc`, `Mul`, `Min`, `Max` | `$inc`, `$mul`, `$min`, `$max` |
| `Rename`, `CurrentDate` | `$rename`, `$currentDate` |
| `Push`, `AddToSet` | `$push`, `$addToSet` (`$each` when there is more than one value) |
| `Pull`, `PullAll`, `PopFirst`, `PopLast` | `$pull`, `$pullAll`, `$pop: -1`, `$pop: 1` |
| `Op` | anything else — `u.Op("$bit", bson.M{"flags": bson.M{"or": 4}})` |

`Doc()` is the `bson.M` it built, and `Err()` the first thing wrong with it — both the same contract as
`Filter()` and `Err()` on a query. Repeated calls merge: two `Set`s share one `$set`, and two `Push`es
on one field push both values, because MongoDB allows one entry per field per operator and overwriting
would drop values silently. Setting one field twice keeps the later value, as an assignment does.

Merging reads an array a caller wrote through `Op` in whatever shape it arrived — `bson.A`, `[]any`,
`[]string` — so pushing onto one appends to it rather than burying it one level deeper:

```go
u := new(good.Update).
    Op("$push", bson.M{"tags": bson.M{"$each": bson.A{"go"}, "$position": 0}}).
    Push("tags", "db")
// {"$push": {"tags": {"$each": ["go", "db"], "$position": 0}}}   — $position kept, nothing nested
```

Build through the pointer, though: an `Update` copied by value shares the document built so far but
carries its own error, so an error recorded on the copy is reported by neither the original nor the
write it is passed to.

**What a write refuses.** Skip, limit and page are `ErrPagedWrite`; an empty filter is
`ErrUnfilteredWrite`; a sort on `DeleteOne` is `ErrSortedDelete`. A sort on `UpdateOne` and `Replace`
is honoured (MongoDB 8.0 and up), and on `Update` and `Delete` it is ignored, because order means
nothing when every match is written.

**Upsert.** The inserted document is built from the update and from the filter's **equality**
conditions only, which is MongoDB's rule and not this package's: after
`Where("age", ">", 18).Upsert(...)` the inserted document has no `age` at all. `SetOnInsert` is how a
`created_at` survives an upsert that turns out to be an update.

### `InsertAll` — a typed slice

```go
res, err := users.InsertAll(ctx, []User{{Name: "Ada"}, {Name: "Bob"}})
```

An empty or nil slice is the driver's error, not this package's: check
`errors.Is(err, mongo.ErrEmptySlice)`. Inserting nothing is not quietly reported as success.

### `Decode` — a cursor into a slice

```go
cur, err := users.Find(ctx, bson.M{"name": "Eve"})
found, err := good.Decode[User](ctx, cur, err)
```

Takes the error from the call that produced the cursor, closes the cursor, never returns nil. A nil
cursor with no error is `ErrNilCursor` — the driver returns one or the other, never neither, so that
pairing is a caller mistake worth reporting rather than reading back as an empty match.

### `Filter` — see what you built

```go
f := users.Where("age", ">=", 18).Where("status", "=", "active").Filter()
// bson.M{"age": bson.M{"$gte": 18}, "status": "active"}
```

The query's own map, not a copy.

### `Projection` — see what you built

```go
p := users.Query().Select("name").Omit("_id").Projection()
// bson.D{{Key: "name", Value: 1}, {Key: "_id", Value: 0}}
```

Ordered, as written, and `nil` until `Select` or `Omit` is called — no projection at all rather than
an empty document, which MongoDB would read as "include nothing but `_id`". The query's own slice,
not a copy.

### `SortDoc` — see what you built

```go
s := users.Query().Sort("-created_at", "_id").SortDoc()
// bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: 1}}
```

Same contract: ordered as written, `nil` until `Sort` is called, the query's own slice.

### `NewQuery` — a query with no collection

For unit tests, as in bug #6 above. Terminal methods return `ErrNoCollection` — a write terminal only
after saying what is wrong with the query itself, so `NewQuery` covers a write path too.

### Errors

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
| `good.ErrEmptyOr` | `Or` got no filters, or one with nothing in it |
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

---

## What `good` does not do

Deliberately, and worth knowing before you adopt it:

- **No cursor-paging API.** No `After()`, no opaque page token, no `{items, total, pages}` result type.
  Cursor paging is `Where("_id", ">", lastID).Sort("_id").Limit(n)` — the manual's own recipe, already
  expressible — and a total count is a second query this package will not hide from you.
- **No aggregate builder.** Use the embedded driver — `users.Aggregate(ctx, pipeline)`, with
  `q.Filter()` as the `$match` stage if you built one. A pipeline is a data structure, and wrapping it
  would be a second language for the one the manual already documents.
- **No approximate count.** `Count` is the accurate one; `users.EstimatedDocumentCount(ctx)` on the
  embedded collection is the O(1) reading, and it takes no filter because it cannot have one.
- **No `And`, `Nor` or `Not` method.** `Where` already ANDs, `$not` is a field operator and arrives through
  the `$`-passthrough, and `$nor` is `Raw(bson.M{"$nor": ...})`. Each would be a second spelling of
  something already here.
- **No text-index or Atlas Search wrapper.** `contains` is a regular expression, not `$text`. When a
  scan is too slow, that is an index decision and a different query language, both of which stay yours.
- **No indexes, transactions or change streams.** Already on the embedded collection, unchanged.
- **No schema, no migrations, no relations, no lazy loading, no identity map.** It is a query builder,
  not an ORM, and that is the ceiling by design.

If you need those, you need something else, and this package will not be quietly in your way while you
use it.

---

## Rules of the road

- **A query is mutable.** Chaining changes the query and returns the same one, like the driver's own
  options builders. So a `*Query` is one request's, not a reusable base: build it from the collection
  each time, and do not share one across goroutines. A `Collection` holds no per-query state and is
  safe to share.
- **An `Update` is mutable too**, and belongs to one write for the same reason. Its zero value works,
  so `var u good.Update` then `u.Set(...)` needs no constructor.
- **Nothing is added behind your back.** No soft deletes, no default scopes, no automatic timestamps,
  no operator guessed from a typo.
- **Two conditions never become one.** `Where`, `Raw` and `Or` merge into what is already there — sharing
  an operator document when they can, going under `$and` when they cannot. Nothing you asked for is
  dropped, and a second `Or` is an AND of two ORs rather than a replacement.
- **A write says no rather than ignoring you.** An option a write command cannot carry is an error, not
  a silent drop, and an empty filter is an error rather than the whole collection.
- **Caller options win.** Driver options passed to a terminal method are applied last.
- **The driver is never hidden.** Collection embedded, filter readable, escape hatch one method away.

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
</content>
