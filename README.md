# Goo Driver

> Better DX on top of the official MongoDB Go driver v2. Same driver, fewer footguns, fluent builder API.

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

`Collection[T]` embeds `*mongo.Collection`, so nothing is taken away — `users.Aggregate()`,
`users.Indexes()`, `users.Watch()` are all still there, and `q.Filter()` hands back the `bson.M` it
built. One dependency: the driver you already have.

## Install

```
go get github.com/riceball-tw/good
```

Go 1.23+ and `go.mongodb.org/mongo-driver/v2`.

```go
type User struct {
    ID    bson.ObjectID `bson:"_id,omitempty"`
    Name  string        `bson:"name"`
    Age   int           `bson:"age"`
    Email string        `bson:"email"`
}

client, err := mongo.Connect(options.Client().ApplyURI("mongodb://localhost:27017"))
users := good.Coll[User](client.Database("app").Collection("users"))

_, err = users.InsertAll(ctx, []User{
    {Name: "Ada", Age: 36, Email: "ada@example.com"},
    {Name: "Bob", Age: 17, Email: "bob@example.com"},
})

adults, err := users.Where("age", ">=", 18).All(ctx)
```

Runnable tour of every method against a real server: `go run ./example` (compose file in
`example/docker-compose.yml`).

## The whole API

Literally. Two types, one builder, one operator table, one error list, three slice helpers.

```go
users := good.Coll[User](db.Collection("users"))   // embeds *mongo.Collection

// ── build ─────────────────────────────────────────────────────────────────
q := users.Query()                          // every document; users.Where(...) is shorthand
q.Where("age", ">=", 18)                    // ANDs, merges, never drops a condition
q.OrWhere("email", "contains", term)        // ORs with everything built so far
q.WhereGroup(fn); q.OrWhereGroup(fn)        // fn builds one bracketed branch, in
                                            //   the same builder: ANDed / ORed in
q.AnyOf(bson.M{"role": "admin"}, bson.M{"role": "owner"})   // twice → AND of two ORs
q.Raw(bson.M{"$expr": expr})                // unchecked escape hatch, still merged
q.ID("507f1f77bcf86cd799439011")            // hex string → ObjectID; other types as given
q.Select("name", "email")                   // or q.Omit("password_hash") — never both
q.Sort("-created_at", "_id")                // ordered, "-" descending
q.Skip(10); q.Limit(20); q.Page(2, 20)      // Page is 1-based and needs a Sort

// ── inspect, no server needed ─────────────────────────────────────────────
q.Filter()       // bson.M
q.Projection()   // bson.D, nil until Select/Omit
q.SortDoc()      // bson.D, nil until Sort
q.Err()          // first build error, or nil
good.NewQuery[User]()                       // collection-less query, for unit tests

// ── read ──────────────────────────────────────────────────────────────────
all, err := q.All(ctx)       // []User, never nil
one, err := q.One(ctx)       // User; mongo.ErrNoDocuments when none
n,   err := q.Count(ctx)     // int64, accurate, honours skip/limit
ok,  err := q.Exists(ctx)    // bool, _id only, stops at the first hit

// ── write — filter required, skip/limit refused ───────────────────────────
res, err := q.Update(ctx, u)      // every match          u is any:
res, err := q.UpdateOne(ctx, u)   // one match            good.Update,
res, err := q.Upsert(ctx, u)      // update or insert     bson.M{"$set": ...},
res, err := q.Replace(ctx, doc)   // whole document       or a mongo.Pipeline
res, err := q.Delete(ctx)         // every match
res, err := q.DeleteOne(ctx)      // one match, no sort allowed
res, err := users.InsertAll(ctx, []User{{Name: "Ada"}})   // no []any copy loop

// ── join — two queries for any number of rows, no relations declared ──────
ids := good.Keys(posts, func(p Post) bson.ObjectID { return p.AuthorID })  // distinct, non-zero
authors, err := users.Where("_id", "in", ids).Select("_id", "name").All(ctx)
byID  := good.By(authors, func(u User) bson.ObjectID { return u.ID })      // belongs-to: one per key
byPost := good.ByAll(comments, func(c Comment) bson.ObjectID { return c.PostID })  // has-many

// ── the Update builder — zero value ready, calls merge ────────────────────
u := good.Set(bson.M{"status": "active"}).       // $set
    SetOnInsert(bson.M{"created_at": now}).      // $setOnInsert
    Unset("nickname").                           // $unset
    Inc("version", 1).Mul("price", 2).           // $inc  $mul
    Min("rank", 100).Max("bonus", 9).            // $min  $max
    Rename("old", "new").CurrentDate("seen_at"). // $rename  $currentDate
    Push("tags", "go", "db").                    // $push, with $each when >1 value
    PushSlice("tags", -100).                     // cap the array to the last 100
    PushSort("tags", 1).PushPosition("tags", 0). // $push's other $each modifiers
    AddToSet("tags", "go").                      // $addToSet
    Pull("tags", "old").PullAll("tags", "a", "b").
    PopFirst("queue").PopLast("queue").          // $pop: -1  /  $pop: 1
    Op("$bit", bson.M{"flags": bson.M{"or": 4}}) // anything else
u.Doc()   // bson.M
u.Err()

// ── the driver, never hidden ──────────────────────────────────────────────
cur, err := users.Find(ctx, bson.M{"name": "Eve"})     // embedded *mongo.Collection
found, err := good.Decode[User](ctx, cur, err)         // closes cur, never nil
q.All(ctx, options.Find().SetLimit(20))                // your options applied last, so they win
```

### Operators

`Where(field, op, value)`. Case and surrounding spaces are forgiven (`"  GTE "` is `>=`). A word not
on this table is an error, never a fallback to equality. Equality produces a bare value, not `$eq`.

| Operator | Aliases | Produces |
|---|---|---|
| `=` | `==`, `eq` | the value itself |
| `!=` | `<>`, `ne` | `$ne` |
| `>` `>=` `<` `<=` | `gt` `gte` `lt` `lte` | `$gt` `$gte` `$lt` `$lte` |
| `in` | | `$in` |
| `nin` | `not in` | `$nin` |
| `all`, `size` | | `$all`, `$size` |
| `exists` | | `$exists`, and it takes a bool |
| `type`, `mod` | | `$type`, `$mod` |
| `elemMatch` | `elem match` | `$elemMatch` |
| `contains` | | `$regex` + `$options: "i"`, **quoted** |
| `starts with` | `startswith` | the same, anchored `^` |
| `ends with` | `endswith` | the same, anchored `$` |
| `like` | | the same, from an SQL `LIKE` pattern |
| `regex` | | `$regex`, raw — never from user input |
| anything starting with `$` | | passed through unchecked: `Where("loc", "$near", p)` |

### Errors

Build errors are recorded, not returned, so the chain stays flat. They come out of `Err()` and out of
every terminal method, so you cannot run a broken query by forgetting to check:

```go
users.Where("age", "bogus", 1).All(ctx)
// nil, good: Where("age", "bogus"): unknown operator "bogus"
```

18 sentinels, all `errors.Is`-able —
[full table](docs/reference.md#errors). Where the driver already names something, `good` uses its
name: `One` returns `mongo.ErrNoDocuments`, an empty `InsertAll` returns `mongo.ErrEmptySlice`.

## Read next

- **[19 footguns](docs/footguns.md)** — the driver code that compiles, runs, returns no error, and is
  wrong, next to what `good` does instead. This is the whole reason the package exists.
- **[Reference](docs/reference.md)** — per-method semantics: merging, quoting, upsert rules, what a
  write refuses, deep paging.
- **[Limits](docs/limits.md)** — what is deliberately not here, and the mutability rules.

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
