# 19 footguns, and what `good` does instead

Every one of these compiles, runs, and returns no error with the raw driver. Each entry is the bug,
then the same thing in `good`.

Jump: [filters](#filters) · [reads](#reads) · [projections--sorting](#projections--sorting) ·
[paging--ids](#paging--ids) · [writes](#writes) · [counting--search](#counting--search) ·
[joins](#joins)

## Filters

### 1. The missing `$` that returns zero rows, silently

A filter key that is not an operator is an *exact subdocument match*, so this looks for an `age`
field literally equal to `{gte: 18}`.

```go
coll.Find(ctx, bson.M{"age": bson.M{"gte": 18}})   // no error. no rows. ever.

users.Where("age", "gtee", 18).Err()
// good: Where("age", "gtee"): unknown operator "gtee"
```

Operators have one place to be spelled, and an unknown one never falls back to equality. The same
error comes out of `All`/`One`, so you cannot run the query by forgetting to check `Err()`.

### 3. Two layers, one field, one condition silently gone

Middleware narrows by tenant, the handler narrows by age, they meet on a `bson.M`:

```go
filter := bson.M{"age": bson.M{"$gte": 18}}
filter["age"] = bson.M{"$lt": 65}          // $gte is gone. working query, wrong rows.

users.Where("age", ">=", 18).Where("age", "<", 65)
// {"age": {"$gte": 18, "$lt": 65}}                     — shared operator document

users.Where("age", ">", 18).Where("age", ">", 21)
// {"age": {"$gt": 18}, "$and": [{"age": {"$gt": 21}}]} — cannot share, so $and
```

Nothing is ever dropped, and no layer needs to know what the others put in the map. This is the one
that matters most in a codebase with permission scoping.

### 17. The second `$or` that erased the first

```go
filter["$or"] = []any{bson.M{"owner": me}, bson.M{"shared": true}}   // what I may see
filter["$or"] = []any{bson.M{"name": t}, bson.M{"email": t}}         // what I searched for
// one key → permission clause gone, tenant-wide search, still looks filtered

q.AnyOf(bson.M{"owner": me}, bson.M{"shared": true}).
  AnyOf(bson.M{"name": t}, bson.M{"email": t})
// (owner or shared) and (name or email) — both in force
```

A second `$or` cannot share the key, so it goes under `$and`. Same for `Raw`.

### 18. The `$exists` that was a string

`$exists` takes a bool, and the server reads what you gave it for BSON truthiness. Measured against
mongo:8, `{"$exists": "false"}` and `{"$exists": ""}` both match documents that **have** the field —
the opposite question, no error, a plausible row count.

```go
coll.Find(ctx, bson.M{"email": bson.M{"$exists": r.URL.Query().Get("has_email")}})

users.Where("email", "exists", false)     // {"$exists": false}
users.Where("email", "exists", "false")   // ErrBadExists, before it leaves the process
users.Where("email", "$exists", 1)        // the truthiness rule, spelled out on purpose
```

The one operator value worth a build-time check, because it is the one the server is happy to
misread. `{"$size": "1"}` already comes back as `Failed to parse $size`, so those need no check.

## Reads

### 2. `null` in your JSON response

```go
var out []User
cur.All(ctx, &out)     // no match → still nil
json.Marshal(out)      // "null", not "[]" — every data.map(...) breaks

out, err := users.Query().All(ctx)
json.Marshal(out)      // "[]"
```

`All` and `Decode` never return a nil slice. There is no `out := []User{}` call site to remember.

### 4. Six lines to decode one query result

Find, check error, remember `defer cur.Close(ctx)`, allocate, decode, check again — per read. A
forgotten `Close` breaks nothing until real traffic piles cursors up.

```go
adults, err := users.Where("age", ">=", 18).All(ctx)             // cursor closed for you

cur, err := users.Find(ctx, bson.M{"name": "Eve"})               // still using raw driver?
found, err := good.Decode[User](ctx, cur, err)                   // pass the error straight in
```

### 5. The `[]any` copy loop, at every insert site

`InsertMany` takes `[]any`, and Go will not convert `[]User` to it:

```go
anys := make([]any, len(docs))
for i := range docs { anys[i] = docs[i] }
_, err := coll.InsertMany(ctx, anys)

_, err := users.InsertAll(ctx, []User{{Name: "Ada"}, {Name: "Bob"}})   // loop lives in the package
```

### 6. A filter you cannot test without a database

The inline filter is the part most likely to be wrong, and testing it means exporting a
`buildFilter` helper or starting a container.

```go
func TestSearchFilter(t *testing.T) {
    q := good.NewQuery[User]().Where("age", ">=", 18).Where("status", "=", "active")

    want := bson.M{"age": bson.M{"$gte": 18}, "status": "active"}
    if !reflect.DeepEqual(q.Filter(), want) {
        t.Errorf("got %v, want %v", q.Filter(), want)
    }
}
```

No server, no mock. `NewQuery` builds a collection-less query; running it returns
`ErrNoCollection` instead of panicking.

## Projections & sorting

### 7. The field you forgot to leave out

The commonest way a password hash reaches a JSON response is a struct that has one and a read that
asked for everything. Projections are a driver option several lines from the query, so they get
skipped; here they are part of it.

```go
var out []User
cur.All(ctx, &out)     // password_hash and internal_note came back too

users.Query().Omit("password_hash", "internal_note").All(ctx)   // {"password_hash": 0, ...}
users.Query().Select("name", "email").All(ctx)                  // {"name": 1, "email": 1}
```

### 8. A projection the server rejects on the first real request

MongoDB will not take a projection that both includes and excludes — `_id` excepted. The driver does
not check, so a test suite with no server never catches it.

```go
options.Find().SetProjection(bson.M{"name": 1, "password": 0})
// server: "Cannot do exclusion on field password in inclusion projection"

users.Query().Select("name").Omit("password")
// good: Omit("password"): cannot mix Select and Omit in one projection

users.Query().Select("name", "_id").Omit("_id")   // fine: the one exception MongoDB allows
```

### 9. The two-key sort that changes its mind between runs

A sort document is *ordered* — first key primary, second breaks ties — and a `bson.M` has no order
while Go randomises map iteration.

```go
options.Find().SetSort(bson.M{"created_at": -1, "_id": 1})
// sometimes sorts by created_at first, sometimes by _id. compiles, runs, no warning.

users.Query().Sort("-created_at", "_id")
// {"created_at": -1, "_id": 1}, in that order, every run
```

A leading `-` is descending. A list of strings has an order, so the sort does.

## Paging & IDs

### 10. Page 2 that shows you row 19 again

```go
skip := (page - 1) * perPage             // page 0 → skip -20
opt := options.Find().SetSkip(skip).SetLimit(perPage)
coll.Find(ctx, filter, opt)              // and no sort at all
```

Three bugs, all accepted: a `0` page from an unvalidated query string sends a negative skip; the
arithmetic is retyped per endpoint; and with no sort [MongoDB promises nothing][skip] about order, so
a document can appear on two pages or on none.

```go
users.Query().Sort("-created_at", "_id").Page(2, 20)   // skip 20, limit 20

users.Query().Page(2, 20)               // good: paging needs a sort
users.Query().Sort("_id").Page(0, 20)   // good: paging value out of range
```

`Page` is 1-based, refuses either argument below 1, refuses a page whose skip overflows `int64`, and
refuses to page an unsorted query. Sort on something unique — `_id` as a tiebreaker.

### 11. The id from the URL that never matches anything

Every id reaching a handler is a string; `_id` is an `ObjectID`; MongoDB [compares types before
values][cmp], so they are never equal. The answer is "no documents" — the same answer as an id that
does not exist, which is why this gets debugged in the wrong place.

```go
coll.FindOne(ctx, bson.M{"_id": r.PathValue("id")})   // mongo.ErrNoDocuments, always

oid, _ := bson.ObjectIDFromHex(idParam)               // the popular shortcut is worse:
coll.FindOne(ctx, bson.M{"_id": oid})                 // hex parse failed → zero OID → matches nothing

u, err := users.Query().ID(idParam).One(ctx)
users.Query().ID(42)          // {"_id": 42} — other key types used as given
users.Query().ID("user-42")   // good: ID("user-42"): not a 24-character hex ObjectID;
                              // for a string _id use Where("_id", "=", id)
```

`good` does not guess from the shape of the string: a genuinely string `_id` uses
`Where("_id", "=", id)`, which cannot be wrong.

## Writes

### 12. The partial update that wiped the document

`UpdateOne` and `ReplaceOne` take the same arguments and mean opposite things. The driver catches a
*missing* `$set`; it cannot catch a replacement you meant as a partial change.

```go
coll.ReplaceOne(ctx, bson.M{"_id": oid}, User{Name: "Ada"})
// email, age, created_at: gone, or written as zero values. one modified document, no error.

users.Query().ID(id).UpdateOne(ctx, good.Set(bson.M{"name": "Ada"}))   // touches name
users.Query().ID(id).Replace(ctx, u)                                   // replaces the document
```

Two names, no shared spelling, and `Replace`'s doc comment says what it drops.

### 13. `$set` built from a request, `{}` at runtime

```go
set := bson.M{}
if req.Name != nil { set["name"] = *req.Name }
coll.UpdateOne(ctx, bson.M{"_id": oid}, bson.M{"$set": set})
// all fields nil → {"$set": {}} → matched, modified nothing, NO error. handler answers "saved".
```

The array version corrupts rather than doing nothing — both legal, both silent, four levels of
braces apart:

```go
bson.M{"$push": bson.M{"tags": []string{"a", "b"}}}                    // ONE element: ["a","b"]
bson.M{"$push": bson.M{"tags": bson.M{"$each": []string{"a", "b"}}}}   // two elements
```

```go
good.Set(fields)                          // empty → good: Set: update has nothing to write
good.Push("tags", "a", "b")               // two elements; $each is not yours to remember
good.Push("tags", "a").Push("tags", "b")  // still two: pushes add up, they do not overwrite
```

`$unset`'s ignored placeholder value and `$pop`'s backwards `-1` go the same way: `Unset("nickname")`,
`PopFirst("queue")`.

### 14. The `Limit(10)` your delete ignored

No write command takes a skip or limit, and none takes a sort except `updateOne`/`replaceOne`. A
builder that carries them into a write must honour them or drop them, and dropping quietly is how
"delete ten" deletes a million.

```go
coll.DeleteMany(ctx, bson.M{"status": "stale"})   // there is no limit to set

users.Where("status", "=", "stale").Limit(10).Delete(ctx)
// good: Delete: skip and limit do not apply to a write
users.Where("status", "=", "stale").Sort("-age").DeleteOne(ctx)
// good: DeleteOne: DeleteOne takes no sort   (it would have deleted an arbitrary one)
users.Query().Delete(ctx)
// good: Delete: write with no filter would match every document
```

No capability lost: emptying a collection is `users.DeleteMany(ctx, bson.M{})` on the embedded
driver collection, where you have to mean it.

## Counting & search

### 15. The count that counted the wrong thing, and the yes/no that cost a full scan

The fast counting call takes no filter at all, so the mistake is not forgetting the filter — it is
believing you passed one, and reading a dashboard number that is every document in the collection.

```go
coll.CountDocuments(ctx, bson.M{"status": "active"})   // accurate
coll.EstimatedDocumentCount(ctx)                       // fast — and no filter parameter

n, _ := coll.CountDocuments(ctx, bson.M{"email": e})
if n > 0 { ... }        // 500k matches, 500k visited, one bit returned
```

Written correctly, existence stops at the first hit and costs a projection plus a three-way error
triage — which is where it goes wrong. `mongo.ErrNoDocuments` returned as an error makes "no such
user" a 500; `err == nil` read as the whole answer turns an unreachable server into "this email is
free", which is a bad thing to invent.

```go
n,  err := users.Where("status", "=", "active").Count(ctx)   // filter already on the query
ok, err := users.Where("email", "=", e).Exists(ctx)          // _id only, stops at first hit
```

`Exists` returns `(false, nil)` for nothing matched and passes every other error up as it is.

### 16. The search box that was a program

```go
coll.Find(ctx, bson.M{"name": bson.M{"$regex": term, "$options": "i"}})
```

Type `C(` and the server answers `Regular expression is invalid: missing closing parenthesis` — a
500 from a search. Type `.*` and everything matches. Type `C++` and it works, quietly meaning a run
of `C`s, so the results include every `Cleo`. `$regex` takes a pattern, and a search term is not a
pattern until someone quotes it — which is the part that gets skipped, because the unquoted version
works for every term without punctuation, i.e. most of them in testing.

```go
users.Where("name", "contains", term)   // quoted, case-insensitive, safe to build from input
users.Where("name", "regex", pat)       // raw, yours, never from input
```

Spelled differently on purpose. `contains`, `starts with`, `ends with` and `like` quote what you give
them; `regex` adds nothing at all, not even the `i` flag.

## Joins

### 19. The query per row that never looked slow in testing

The loop is the obvious way to write it, and it is correct: right answer, no error, three rows in the
test fixture and three round trips nobody notices.

```go
for i, p := range posts {
    posts[i].Author, _ = users.Query().ID(p.AuthorID).One(ctx)   // 1 + N queries
}
```

A page of 20 is 21 queries; a report over 5,000 rows is 5,001, each one a network round trip, and the
endpoint that was fine for a year gets slow the month the collection grows. Nothing in the code says
so — the bug is the shape, not the call, so no error and no test result points at it.

```go
ids := good.Keys(posts, func(p Post) bson.ObjectID { return p.AuthorID })
authors, err := users.Where("_id", "in", ids).Select("_id", "name").All(ctx)
byID := good.By(authors, func(u User) bson.ObjectID { return u.ID })
for i := range posts {
    posts[i].Author = byID[posts[i].AuthorID]
}
```

Two queries for any number of rows. `Keys` asks for each key once and leaves the unset ones out, `By`
indexes what came back, and the `in` query stays yours: projected, sortable, inspectable. Use `ByAll`
when the key is on the child and one parent has many, and see
[Keys / By / ByAll](reference.md#keys-by-and-byall) for the rest. It is not a relation and there is
nothing to declare — which is also why nothing here can fire a query behind your back later.

[skip]: https://www.mongodb.com/docs/manual/reference/method/cursor.skip/
[cmp]: https://www.mongodb.com/docs/manual/reference/bson-type-comparison-order/
