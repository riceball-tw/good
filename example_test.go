package good_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/riceball-tw/good"
)

// The examples below without an "Output" comment are compiled but not run, so
// the snippets in README.md cannot silently drift from the package. These two
// stand in for a live server.
var (
	ctx context.Context
	db  *mongo.Database
)

// show renders a filter with its keys sorted. Printing a bson.M directly gives
// Extended JSON in Go map order, which differs from run to run, so it cannot be
// checked against an expected output.
func show(filter bson.M) string {
	b, err := json.Marshal(filter)
	if err != nil {
		return fmt.Sprint(filter)
	}
	return string(b)
}

// showD renders a projection or a sort the way you would have written it by
// hand. Printing a bson.D gives Extended JSON, where 1 comes out as
// {"$numberInt":"1"}; the order, which is the point of a bson.D, is the same
// either way.
func showD(d bson.D) string {
	parts := make([]string, 0, len(d))
	for _, e := range d {
		parts = append(parts, fmt.Sprintf("%q: %v", e.Key, e.Value))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func Example() {
	users := good.Coll[User](db.Collection("users"))

	if _, err := users.InsertAll(ctx, []User{
		{Name: "Ada", Age: 36, Email: "ada@example.com"},
		{Name: "Bob", Age: 17, Email: "bob@example.com"},
	}); err != nil {
		log.Fatal(err)
	}

	adults, err := users.
		Where("age", ">=", 18).
		Where("status", "=", "active").
		All(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%d adults", len(adults))
}

// Coll pairs a driver collection with the type its documents decode into. The
// driver collection is embedded, so nothing it offers is taken away: Indexes,
// Watch, Aggregate and the rest are still reached through the same value.
func ExampleColl() {
	users := good.Coll[User](db.Collection("users"))

	// Added by this package, because it needs to know about User.
	adults, err := users.Where("age", ">=", 18).All(ctx)
	if err != nil {
		log.Fatal(err)
	}

	// Still the driver's, untouched.
	total, err := users.CountDocuments(ctx, bson.M{})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%d adults of %d users", len(adults), total)
}

// Query starts from an empty filter, which matches every document. It is the
// way to reach a terminal method without a condition.
func ExampleCollection_Query() {
	users := good.Coll[User](db.Collection("users"))

	everyone, err := users.Query().All(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Print(len(everyone))
}

// Where on a collection is shorthand for Query().Where(...), so the common case
// starts one call shorter.
func ExampleCollection_Where() {
	users := good.Coll[User](db.Collection("users"))

	admins, err := users.Where("tags", "in", []string{"admin"}).All(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Print(len(admins))
}

// InsertAll takes a typed slice. The driver's InsertMany takes []any, which
// means a conversion loop at every call site; this does it once, inside.
func ExampleCollection_InsertAll() {
	users := good.Coll[User](db.Collection("users"))

	res, err := users.InsertAll(ctx, []User{
		{Name: "Ada", Age: 36, Email: "ada@example.com"},
		{Name: "Grace", Age: 45, Email: "grace@example.com"},
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("inserted %d", len(res.InsertedIDs))
}

// Inserting nothing is not quietly reported as success: an empty slice is
// rejected by the driver, and that error is what comes back.
func ExampleCollection_InsertAll_empty() {
	users := good.Coll[User](db.Collection("users"))

	_, err := users.InsertAll(ctx, nil)
	log.Print(errors.Is(err, mongo.ErrEmptySlice)) // true
}

// Conditions are joined with AND, and equality is a bare value rather than
// {"$eq": ...}.
func ExampleQuery_Where() {
	q := good.NewQuery[User]().
		Where("age", ">=", 18).
		Where("status", "=", "active")

	fmt.Println(show(q.Filter()))
	// Output: {"age":{"$gte":18},"status":"active"}
}

// A range on one field merges into a single operator document.
func ExampleQuery_Where_range() {
	q := good.NewQuery[User]().
		Where("age", ">=", 18).
		Where("age", "<", 65)

	fmt.Println(show(q.Filter()))
	// Output: {"age":{"$gte":18,"$lt":65}}
}

// Two conditions that cannot share an operator document do not overwrite each
// other: the newcomer goes into a top-level $and.
func ExampleQuery_Where_repeated() {
	q := good.NewQuery[User]().
		Where("age", ">", 18).
		Where("age", ">", 21)

	fmt.Println(show(q.Filter()))
	// Output: {"$and":[{"age":{"$gt":21}}],"age":{"$gt":18}}
}

// The full operator set: =, !=, >, >=, <, <=, in, nin. Case and surrounding
// spaces are forgiven, and gt/gte/lt/lte/ne/eq work as words.
func ExampleQuery_Where_operators() {
	q := good.NewQuery[User]().
		Where("status", "!=", "deleted").
		Where("tags", "in", []string{"admin", "ops"}).
		Where("role", "nin", []string{"banned"}).
		Where("age", "GTE", 18) // case and spaces forgiven

	fmt.Println(show(q.Filter()))
	// Output: {"age":{"$gte":18},"role":{"$nin":["banned"]},"status":{"$ne":"deleted"},"tags":{"$in":["admin","ops"]}}
}

// The string operators quote every regular-expression metacharacter in the
// value, so a search term can be handed to them exactly as it was typed.
func ExampleQuery_Where_contains() {
	q := good.NewQuery[User]().Where("name", "contains", "C++")

	fmt.Println(show(q.Filter()))
	// Output: {"name":{"$options":"i","$regex":"C\\+\\+"}}
}

// starts with and ends with are the same quoting, anchored. The anchor is what
// lets starts with use an index, which contains cannot.
func ExampleQuery_Where_startsWith() {
	q := good.NewQuery[User]().Where("name", "starts with", "Ada")

	fmt.Println(show(q.Filter()))
	// Output: {"name":{"$options":"i","$regex":"^Ada"}}
}

// like takes an SQL LIKE pattern: % is any run of characters, _ is any single
// one, and everything else — including a regex metacharacter — is a literal.
// It is anchored at both ends, so a pattern with no wildcards is an exact match.
func ExampleQuery_Where_like() {
	q := good.NewQuery[User]().Where("name", "like", "%bo_b%")

	fmt.Println(show(q.Filter()))
	// Output: {"name":{"$options":"i","$regex":"^.*bo.b.*$"}}
}

// regex is the escape hatch: passed through as given, with no flags added, so
// the pattern is only ever the one that was written. Never hand it a value from
// outside the program.
func ExampleQuery_Where_regex() {
	q := good.NewQuery[User]().Where("name", "regex", "^a.*z$")

	fmt.Println(show(q.Filter()))
	// Output: {"name":{"$regex":"^a.*z$"}}
}

// Nothing is added, which is what makes bson.Regex the way to ask for flags:
// the server rejects one beside an $options key.
func ExampleQuery_Where_regexFlags() {
	q := good.NewQuery[User]().
		Where("name", "regex", bson.Regex{Pattern: "^a", Options: "i"})

	cond := q.Filter()["name"].(bson.M)
	fmt.Printf("%#v, keys: %d\n", cond["$regex"], len(cond))
	// Output: bson.Regex{Pattern:"^a", Options:"i"}, keys: 1
}

// A value that is not a string is refused rather than formatted: the fmt.Sprint
// of a bson.M would be quoted and searched for as the literal "map[$gt:3]",
// which is a filter that runs and matches nothing.
func ExampleQuery_Where_badPattern() {
	q := good.NewQuery[User]().Where("age", "contains", 3)

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrBadPattern))
	// Output:
	// good: Where("age", "contains"): string operator needs a string, got int
	// true
}

// The array and meta operators: all, size, exists, type, mod and elemMatch.
func ExampleQuery_Where_arrays() {
	q := good.NewQuery[User]().
		Where("tags", "all", []string{"go", "db"}).
		Where("tags", "size", 2).
		Where("email", "exists", false)

	fmt.Println(show(q.Filter()))
	// Output: {"email":{"$exists":false},"tags":{"$all":["go","db"],"$size":2}}
}

// exists takes a bool and nothing else. MongoDB reads any other value for
// truthiness without complaint, so an unparsed "false" from a query string would
// match the documents that do have the field — the opposite of the question.
func ExampleQuery_Where_badExists() {
	q := good.NewQuery[User]().Where("email", "exists", "false")

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrBadExists))
	// Output:
	// good: Where("email", "exists"): "exists" needs true or false, got string
	// true
}

// An operator beginning with "$" is passed to the server as spelled, so one this
// package has no word for still works. It is not checked, and it keeps its case,
// because the server's names are camelCase and it rejects the rest.
func ExampleQuery_Where_passthrough() {
	q := good.NewQuery[User]().
		Where("age", "$not", bson.M{"$gt": 5}).
		Where("loc", "$near", 1).
		Where("loc", "$maxDistance", 500) // shares the field document

	fmt.Println(show(q.Filter()))
	// Output: {"age":{"$not":{"$gt":5}},"loc":{"$maxDistance":500,"$near":1}}
}

// A blank field name is an error rather than a query the server would accept
// and match nothing with.
func ExampleQuery_Where_emptyField() {
	q := good.NewQuery[User]().Where("   ", "=", 18)

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrEmptyField))
	// Output:
	// good: Where(op "="): empty field name
	// true
}

// ID converts a 24-character hex string to an ObjectID, so the id from a URL or
// from a JSON body is matched against the right type. Handing the string itself
// to the driver builds a legal filter that returns no documents.
func ExampleQuery_ID() {
	q := good.NewQuery[User]().ID("507f1f77bcf86cd799439011")

	fmt.Println(show(q.Filter()))
	// Output: {"_id":"507f1f77bcf86cd799439011"}
}

// ID uses any type other than string as given, so integer, UUID and custom keys
// keep working.
func ExampleQuery_ID_literal() {
	q := good.NewQuery[User]().ID(42)

	fmt.Println(show(q.Filter()))
	// Output: {"_id":42}
}

// ID refuses a string that is not a hex ObjectID instead of matching it
// literally, and says where such an id belongs.
func ExampleQuery_ID_badID() {
	q := good.NewQuery[User]().ID("user-42")

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrBadID))
	// Output:
	// good: ID("user-42"): not a 24-character hex ObjectID; for a string _id use Where("_id", "=", id)
	// true
}

// Raw joins a hand-written filter with AND. Nothing in it is checked, which is
// what makes it the escape hatch: a top-level operator, a geospatial query, or a
// filter you already have.
func ExampleQuery_Raw() {
	q := good.NewQuery[User]().
		Where("status", "=", "active").
		Raw(bson.M{"$expr": bson.M{"$gt": []any{"$spent", "$budget"}}})

	fmt.Println(show(q.Filter()))
	// Output: {"$expr":{"$gt":["$spent","$budget"]},"status":"active"}
}

// Each key is merged the way Where's are, so a field that already has a
// condition keeps both rather than losing one.
func ExampleQuery_Raw_merges() {
	q := good.NewQuery[User]().
		Where("age", ">=", 18).
		Raw(bson.M{"age": bson.M{"$lt": 65}})

	fmt.Println(show(q.Filter()))
	// Output: {"age":{"$gte":18,"$lt":65}}
}

// AnyOf matches any one of the given filters, joined to the rest with AND.
func ExampleQuery_AnyOf() {
	q := good.NewQuery[User]().
		Where("status", "=", "active").
		AnyOf(bson.M{"role": "admin"}, bson.M{"role": "owner"})

	fmt.Println(show(q.Filter()))
	// Output: {"$or":[{"role":"admin"},{"role":"owner"}],"status":"active"}
}

// Called twice it composes rather than overwriting: the second $or goes under
// $and, so the query means (admin or owner) and (eu or us).
func ExampleQuery_AnyOf_twice() {
	q := good.NewQuery[User]().
		AnyOf(bson.M{"role": "admin"}, bson.M{"role": "owner"}).
		AnyOf(bson.M{"region": "eu"}, bson.M{"region": "us"})

	fmt.Println(show(q.Filter()))
	// Output: {"$and":[{"$or":[{"region":"eu"},{"region":"us"}]}],"$or":[{"role":"admin"},{"role":"owner"}]}
}

// A compound cursor page: the sort key is not unique, so _id breaks the tie and
// the two cases have to be an OR. Single-key cursor paging needs no AnyOf —
// Where("_id", ">", last).Sort("_id").Limit(n) is the whole recipe.
func ExampleQuery_AnyOf_cursorPage() {
	lastAt, lastID := "2026-08-01", "507f1f77bcf86cd799439011"

	q := good.NewQuery[User]().
		AnyOf(
			bson.M{"created_at": bson.M{"$lt": lastAt}},
			bson.M{"created_at": lastAt, "_id": bson.M{"$gt": lastID}},
		).
		Sort("-created_at", "_id").
		Limit(20)

	fmt.Println(show(q.Filter()))
	// Output: {"$or":[{"created_at":{"$lt":"2026-08-01"}},{"_id":{"$gt":"507f1f77bcf86cd799439011"},"created_at":"2026-08-01"}]}
}

// An empty branch is refused. The server rejects an empty $or outright, and a
// branch of {} matches every document, so a query meant to narrow would return
// the whole collection.
func ExampleQuery_AnyOf_empty() {
	q := good.NewQuery[User]().AnyOf(bson.M{"role": "admin"}, bson.M{})

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrEmptyOr))
	// Output:
	// good: AnyOf(branch 2): or has nothing to match on
	// true
}

// OrWhere joins its condition to everything built so far with OR, and takes the
// same road through Where's operator table — so the pattern is quoted here too.
func ExampleQuery_OrWhere() {
	q := good.NewQuery[User]().
		Where("name", "contains", "bo").
		OrWhere("email", "contains", "bo")

	fmt.Println(show(q.Filter()))
	// Output: {"$or":[{"name":{"$options":"i","$regex":"bo"}},{"email":{"$options":"i","$regex":"bo"}}]}
}

// Everything after an OrWhere is ANDed with the whole alternative, so a chain
// reads left to right: (a or b) and c. SQL binds AND tighter and would read the
// same line as a or (b and c) — WhereGroup is how that one is written here.
func ExampleQuery_OrWhere_precedence() {
	q := good.NewQuery[User]().
		Where("a", "=", 1).
		OrWhere("b", "=", 2).
		Where("c", "=", 3)

	fmt.Println(show(q.Filter()))
	// Output: {"$or":[{"a":1},{"b":2}],"c":3}
}

// WhereGroup builds one bracketed branch in a closure and ANDs it in. The query
// the closure gets is an ordinary one, so the operator table, the quoting and
// the field-name checks all work inside a group.
func ExampleQuery_WhereGroup() {
	term := "bo"

	q := good.NewQuery[User]().
		Where("status", "=", "active").
		WhereGroup(func(g *good.Query[User]) {
			g.Where("name", "contains", term).OrWhere("email", "contains", term)
		})

	fmt.Println(show(q.Filter()))
	// Output: {"$or":[{"name":{"$options":"i","$regex":"bo"}},{"email":{"$options":"i","$regex":"bo"}}],"status":"active"}
}

// OrWhereGroup makes the branch the alternative to everything built so far:
// owner, or an admin of the team.
func ExampleQuery_OrWhereGroup() {
	q := good.NewQuery[User]().
		Where("owner_id", "=", "u1").
		OrWhereGroup(func(g *good.Query[User]) {
			g.Where("role", "=", "admin").Where("team", "=", "core")
		})

	fmt.Println(show(q.Filter()))
	// Output: {"$or":[{"owner_id":"u1"},{"role":"admin","team":"core"}]}
}

// A group's query is a query, so groups nest: active and (owner or (admin and
// team)).
func ExampleQuery_WhereGroup_nested() {
	q := good.NewQuery[User]().
		Where("status", "=", "active").
		WhereGroup(func(g *good.Query[User]) {
			g.Where("owner_id", "=", "u1").
				OrWhereGroup(func(g2 *good.Query[User]) {
					g2.Where("role", "=", "admin").Where("team", "=", "core")
				})
		})

	fmt.Println(show(q.Filter()))
	// Output: {"$or":[{"owner_id":"u1"},{"role":"admin","team":"core"}],"status":"active"}
}

// An error made inside the closure is recorded on the query outside it, and
// names the call that was wrong rather than the group.
func ExampleQuery_WhereGroup_error() {
	q := good.NewQuery[User]().
		Where("status", "=", "active").
		WhereGroup(func(g *good.Query[User]) { g.Where("age", "bogus", 1) })

	fmt.Println(q.Err())
	fmt.Println(show(q.Filter()))
	// Output:
	// good: Where("age", "bogus"): unknown operator "bogus"
	// {"status":"active"}
}

// A group that built no condition is nothing to be an alternative to, and
// {"$or": [{}, ...]} matches every document — so OrWhereGroup refuses it, where
// WhereGroup simply has nothing to add.
func ExampleQuery_OrWhereGroup_empty() {
	q := good.NewQuery[User]().
		Where("status", "=", "active").
		OrWhereGroup(func(g *good.Query[User]) {})

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrEmptyOr))
	// Output:
	// good: OrWhereGroup: the group built no condition: or has nothing to match on
	// true
}

// Filter returns the bson.M built so far — for a log line, a test assertion, or
// a driver call this package does not wrap.
//
// It is the query's own map, not a copy: writing to it changes the query.
func ExampleQuery_Filter() {
	q := good.NewQuery[User]().Where("age", ">=", 18)

	fmt.Println(show(q.Filter()))
	// Output: {"age":{"$gte":18}}
}

// Filter hands a query off to a driver call this package has no method for.
func ExampleQuery_Filter_driver() {
	users := good.Coll[User](db.Collection("users"))

	q := users.Where("age", ">=", 18)
	if q.Err() != nil {
		log.Fatal(q.Err())
	}

	n, err := users.CountDocuments(ctx, q.Filter())
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%d adults", n)
}

// Select limits the returned fields to the ones named. _id comes back unless
// you Omit it.
func ExampleQuery_Select() {
	q := good.NewQuery[User]().
		Where("age", ">=", 18).
		Select("name", "email")

	fmt.Println(showD(q.Projection()))
	// Output: {"name": 1, "email": 1}
}

// Omit drops fields from the returned documents — the shape to reach for when
// the struct carries something a response must not.
func ExampleQuery_Omit() {
	q := good.NewQuery[User]().Omit("password_hash", "internal_note")

	fmt.Println(showD(q.Projection()))
	// Output: {"password_hash": 0, "internal_note": 0}
}

// Omit("_id") is the one exclusion MongoDB allows alongside Select, so listing
// the fields you want and then dropping _id works.
func ExampleQuery_Omit_id() {
	q := good.NewQuery[User]().Select("name", "email").Omit("_id")

	fmt.Println(showD(q.Projection()))
	fmt.Println(q.Err())
	// Output:
	// {"name": 1, "email": 1, "_id": 0}
	// <nil>
}

// Any other mix is refused where the mistake was made, rather than by the
// server on the first request that runs it.
func ExampleQuery_Select_mixed() {
	q := good.NewQuery[User]().Select("name").Omit("email")

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrMixedProjection))
	// Output:
	// good: Omit("email"): cannot mix Select and Omit in one projection
	// true
}

// Projection returns the bson.D built so far, in the order the fields were
// named — for a log line, a test assertion, or a driver call this package does
// not wrap. It is nil until Select or Omit is called.
//
// It is the query's own slice, not a copy.
func ExampleQuery_Projection() {
	q := good.NewQuery[User]().Select("name").Omit("_id")

	fmt.Println(showD(q.Projection()))
	// Output: {"name": 1, "_id": 0}
}

// Sort takes the compact spec mongosh uses: a leading "-" is descending, "+" or
// nothing ascending. The keys are sorted by in the order they are named, which is
// why the sort is a bson.D — a bson.M would give the driver a different primary
// key from one run to the next.
func ExampleQuery_Sort() {
	q := good.NewQuery[User]().Sort("-created_at", "_id")

	fmt.Println(showD(q.SortDoc()))
	// Output: {"created_at": -1, "_id": 1}
}

// Naming a key twice sets it once, in the position it was first named, so the
// primary sort does not move under the caller.
func ExampleQuery_Sort_repeated() {
	q := good.NewQuery[User]().Sort("age", "name").Sort("-age")

	fmt.Println(showD(q.SortDoc()))
	// Output: {"age": -1, "name": 1}
}

// A spec with no field name left in it is an error: an empty sort document means
// no sorting at all, and looking sorted while doing nothing is worse than a
// refusal.
func ExampleQuery_Sort_emptyField() {
	q := good.NewQuery[User]().Sort("-")

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrEmptyField))
	// Output:
	// good: Sort("-"): empty field name
	// true
}

// SortDoc returns the bson.D built so far — for a log line, a test assertion, or
// a driver call this package does not wrap. It is nil until Sort is called.
//
// It is the query's own slice, not a copy.
func ExampleQuery_SortDoc() {
	q := good.NewQuery[User]().Sort("-age")

	fmt.Println(showD(q.SortDoc()))
	// Output: {"age": -1}
}

// Skip discards the first n matches. Skipping makes the server scan and throw
// away everything before n, so a large skip is slow whatever the index; see
// [Query.Limit] for the shape to page deep with.
func ExampleQuery_Skip() {
	users := good.Coll[User](db.Collection("users"))

	rest, err := users.Query().Sort("name").Skip(10).All(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Print(len(rest))
}

// Limit caps how many documents come back. Sorted by a unique key and filtered
// on it, it is also the whole of cursor paging — the alternative the MongoDB
// manual recommends over a skip that grows with the page number.
func ExampleQuery_Limit() {
	users := good.Coll[User](db.Collection("users"))

	var lastID any
	for {
		q := users.Query().Sort("_id").Limit(20)
		if lastID != nil {
			q = q.Where("_id", ">", lastID)
		}
		page, err := q.All(ctx)
		if err != nil {
			log.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		lastID = page[len(page)-1].ID
	}
}

// Page sets skip and limit from a 1-based page number, so the (page-1)*perPage
// arithmetic is written once rather than at every call site.
func ExampleQuery_Page() {
	users := good.Coll[User](db.Collection("users"))

	// Sort on something unique — _id as a tiebreaker after the key you care
	// about — or documents can appear on two pages, or on none, while the
	// collection is being written to.
	page, err := users.Query().Sort("-created_at", "_id").Page(2, 20).All(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Print(len(page))
}

// A page number below 1 is refused rather than read as the first page, since it
// usually means an unvalidated query string reached the call.
func ExampleQuery_Page_badArgument() {
	q := good.NewQuery[User]().Sort("_id").Page(0, 20)

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrBadPaging))
	// Output:
	// good: Page(0, 20): paging value out of range
	// true
}

// So is a page far enough out that its skip does not fit in an int64:
// (page-1)*perPage would wrap around to a small skip and answer with page 1 of
// the same query.
func ExampleQuery_Page_overflow() {
	q := good.NewQuery[User]().Sort("_id").Page(1<<62+1, 4)

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrBadPaging))
	// Output:
	// good: Page(4611686018427387905, 4): paging value out of range
	// true
}

// Paging an unsorted query is refused too. MongoDB promises nothing about the
// order of an unsorted query, so its page 2 is not the second page of anything:
// pages can overlap or skip documents between one request and the next. Sort may
// come before or after Page.
func ExampleQuery_Page_unsorted() {
	q := good.NewQuery[User]().Page(2, 20)

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrUnsortedPage))
	fmt.Println(q.Sort("_id").Err())
	// Output:
	// good: Page(2, 20): paging needs a sort
	// true
	// <nil>
}

// All decodes every match. The result is never nil, so an empty match encodes
// as [] rather than null.
func ExampleQuery_All() {
	users := good.Coll[User](db.Collection("users"))

	adults, err := users.Where("age", ">=", 18).All(ctx)
	if err != nil {
		log.Fatal(err)
	}
	for _, u := range adults {
		log.Print(u.Name)
	}
}

// An operator this package does not know is an error, never a fallback to
// equality.
func ExampleQuery_Err() {
	q := good.NewQuery[User]().Where("age", "bigger than", 18)

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrBadOperator))
	// Output:
	// good: Where("age", "bigger than"): unknown operator "bigger than"
	// true
}

// A field name beginning with "$" belongs to the query language, not to your
// documents — and "$and" is where the package puts conditions that cannot share
// a field document.
func ExampleQuery_Where_reservedField() {
	q := good.NewQuery[User]().Where("$and", "=", 1)

	fmt.Println(q.Err())
	fmt.Println(errors.Is(q.Err(), good.ErrReservedField))
	// Output:
	// good: Where("$and", "="): reserved field name
	// true
}

// NewQuery attaches no collection, so a filter can be built and asserted on
// without a server.
func ExampleNewQuery() {
	q := good.NewQuery[User]().Where("age", ">=", 18)

	fmt.Println(show(q.Filter()))

	_, err := q.All(context.Background())
	fmt.Println(errors.Is(err, good.ErrNoCollection))
	// Output:
	// {"age":{"$gte":18}}
	// true
}

// One reports a miss with the driver's own sentinel.
func ExampleQuery_One() {
	users := good.Coll[User](db.Collection("users"))

	u, err := users.Where("email", "=", "ada@example.com").One(ctx)
	switch {
	case errors.Is(err, mongo.ErrNoDocuments):
		log.Print("no such user")
	case err != nil:
		log.Fatal(err)
	default:
		log.Print(u.Name)
	}
}

// Driver options passed to a terminal method are applied after the query's own,
// so anything this package does not wrap is one argument away.
func ExampleQuery_All_options() {
	users := good.Coll[User](db.Collection("users"))

	got, err := users.Query().All(ctx,
		options.Find().SetLimit(20).SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		log.Fatal(err)
	}
	log.Print(len(got))
}

// "Applied after" is what makes a caller's projection replace the query's own
// rather than merge with it: only the caller's is sent.
func ExampleQuery_All_optionsWin() {
	users := good.Coll[User](db.Collection("users"))

	got, err := users.Query().Select("name").All(ctx,
		options.Find().SetProjection(bson.D{{Key: "email", Value: 1}}))
	if err != nil {
		log.Fatal(err)
	}
	log.Print(len(got)) // email came back, name did not
}

// Count counts the matches. It is the accurate count, so it is also the one that
// costs a pass over them; coll.EstimatedDocumentCount(ctx) on the embedded
// collection is the O(1) approximation, and takes no filter at all.
func ExampleQuery_Count() {
	users := good.Coll[User](db.Collection("users"))

	n, err := users.Where("status", "=", "active").Count(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%d active", n)
}

// Count honours the skip and the limit, so the total a pager needs is the count
// of the query before it was paged.
func ExampleQuery_Count_total() {
	users := good.Coll[User](db.Collection("users"))
	q := users.Where("status", "=", "active").Sort("-created_at", "_id")

	total, err := q.Count(ctx)
	if err != nil {
		log.Fatal(err)
	}
	page, err := q.Page(2, 20).All(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Print(total, len(page))

	// Asked in the other order, set the paging back to zero — which is the same
	// as never having called it:
	//
	//	total, err := q.Skip(0).Limit(0).Count(ctx)
}

// Exists asks for one document and only its _id, so the server stops at the
// first hit. Counting instead makes it visit every match to answer one bit.
func ExampleQuery_Exists() {
	users := good.Coll[User](db.Collection("users"))

	taken, err := users.Where("email", "=", "ada@example.com").Exists(ctx)
	if err != nil {
		// Not "nothing matched" — that is (false, nil). This is a real failure.
		log.Fatal(err)
	}
	log.Print(taken)
}

// Exists ignores the paging, so it answers the same question on a paged query as
// on the query it was paged from. Ask a number for "is there anything on this
// page".
func ExampleQuery_Exists_paged() {
	users := good.Coll[User](db.Collection("users"))
	q := users.Where("status", "=", "active").Sort("_id")

	anyAtAll, err := q.Exists(ctx)
	if err != nil {
		log.Fatal(err)
	}
	onPage5, err := q.Page(5, 20).Count(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Print(anyAtAll, onPage5 > 0)
}

// Ignoring the paging does not make an unsorted Page acceptable: the mistake is
// the Page call, and every terminal reports the errors made while building.
func ExampleQuery_Exists_unsortedPage() {
	_, err := good.NewQuery[User]().Page(2, 20).Exists(context.Background())

	fmt.Println(err)
	fmt.Println(errors.Is(err, good.ErrUnsortedPage))
	// Output:
	// good: Page(2, 20): paging needs a sort
	// true
}

// Decode drains a cursor from a call made directly on the embedded driver
// collection, taking that call's error so no check is needed in between.
func ExampleDecode() {
	users := good.Coll[User](db.Collection("users"))

	cur, err := users.Find(ctx, bson.M{"name": "Eve"})
	found, err := good.Decode[User](ctx, cur, err)
	if err != nil {
		log.Fatal(err)
	}
	log.Print(len(found))
}

// A nil cursor with no error is reported rather than read back as an empty
// result: the driver returns one or the other, never neither, so that pairing
// is a caller mistake.
func ExampleDecode_nilCursor() {
	_, err := good.Decode[User](context.Background(), nil, nil)

	fmt.Println(err)
	fmt.Println(errors.Is(err, good.ErrNilCursor))
	// Output:
	// good: Decode: nil cursor
	// true
}

// An Update is built one operator at a time and passed to a write terminal. The
// zero value is ready to use, so no constructor is required.
func ExampleUpdate() {
	var u good.Update
	u.Set(bson.M{"status": "active"}).Inc("version", 1).CurrentDate("updated_at")

	fmt.Println(show(u.Doc()))
	// Output:
	// {"$currentDate":{"updated_at":true},"$inc":{"version":1},"$set":{"status":"active"}}
}

// The whole operator set in one update, so each one's shape is documented as
// more than a name.
func ExampleUpdate_operators() {
	u := good.Set(bson.M{"name": "Ada"}).
		SetOnInsert(bson.M{"created_at": "2026-01-01"}).
		Unset("nickname").
		Inc("logins", 1).
		Mul("score", 2).
		Min("floor", 0).
		Max("ceiling", 100).
		Rename("mail", "email").
		CurrentDate("updated_at").
		Push("tags", "go", "db").
		AddToSet("roles", "admin").
		Pull("flags", "draft").
		PullAll("codes", "a", "b").
		PopFirst("queue").
		PopLast("history")

	fmt.Println(show(u.Doc()))
	// Output:
	// {"$addToSet":{"roles":"admin"},"$currentDate":{"updated_at":true},"$inc":{"logins":1},"$max":{"ceiling":100},"$min":{"floor":0},"$mul":{"score":2},"$pop":{"history":1,"queue":-1},"$pull":{"flags":"draft"},"$pullAll":{"codes":["a","b"]},"$push":{"tags":{"$each":["go","db"]}},"$rename":{"mail":"email"},"$set":{"name":"Ada"},"$setOnInsert":{"created_at":"2026-01-01"},"$unset":{"nickname":""}}
}

// Set is the partial change: the fields named are written, everything else in
// the document is left alone.
func ExampleSet() {
	users := good.Coll[User](db.Collection("users"))

	res, err := users.Where("_id", "=", "507f1f77bcf86cd799439011").
		UpdateOne(ctx, good.Set(bson.M{"email": "ada@example.com"}))
	if err != nil {
		log.Fatal(err)
	}
	log.Print(res.MatchedCount)
}

// SetOnInsert fills in the fields that belong to a document's creation, so an
// Upsert that turns out to be an update leaves them as they were.
func ExampleSetOnInsert() {
	counters := good.Coll[User](db.Collection("counters"))

	_, err := counters.Where("day", "=", "2026-08-05").
		Upsert(ctx, good.Inc("hits", 1).SetOnInsert(bson.M{"created_at": "2026-08-05"}))
	if err != nil {
		log.Fatal(err)
	}
}

// Unset removes fields. MongoDB wants a value for each one and ignores it, so
// this fills the placeholder in.
func ExampleUnset() {
	fmt.Println(show(good.Unset("nickname", "note").Doc()))
	// Output:
	// {"$unset":{"nickname":"","note":""}}
}

// Inc is the reason to update rather than read, add and write back: the server
// does the addition, so two callers incrementing at once both count.
func ExampleInc() {
	posts := good.Coll[User](db.Collection("posts"))

	if _, err := posts.Query().ID("507f1f77bcf86cd799439011").
		UpdateOne(ctx, good.Inc("views", 1)); err != nil {
		log.Fatal(err)
	}
}

// Push appends to an array. Several values are several elements; pushing twice
// adds up rather than the second call replacing the first.
func ExamplePush() {
	u := good.Push("tags", "go").Push("tags", "db", "mongo")

	fmt.Println(show(u.Doc()))
	// Output:
	// {"$push":{"tags":{"$each":["go","db","mongo"]}}}
}

// One value is one element, whatever that value is — so a slice pushed as a
// single value becomes a nested array. Spread it to append its elements.
func ExampleUpdate_Push() {
	vals := []any{"go", "db"}

	fmt.Println(show(good.Push("tags", vals).Doc()))
	fmt.Println(show(good.Push("tags", vals...).Doc()))
	// Output:
	// {"$push":{"tags":["go","db"]}}
	// {"$push":{"tags":{"$each":["go","db"]}}}
}

// PushSlice caps an array to its most recent entries — a log kept to the last
// 100 — and PushSort and PushPosition are the same $each modifier by another
// name. All three add an $each of their own when Push was never called, so
// the array is still trimmed even on an update that pushes nothing new.
func ExampleUpdate_PushSlice() {
	u := good.Push("log", "entry").PushSlice("log", -100)

	fmt.Println(show(u.Doc()))
	// Output:
	// {"$push":{"log":{"$each":["entry"],"$slice":-100}}}
}

// Op reaches an operator this package has no method for. Only the "$" is
// checked: which operator it is, is your business.
func ExampleUpdate_Op() {
	u := new(good.Update).Op("$bit", bson.M{"flags": bson.M{"or": 4}})

	fmt.Println(show(u.Doc()))
	// Output:
	// {"$bit":{"flags":{"or":4}}}
}

// Pushing onto a $each an earlier Op put there appends to it, whatever slice
// kind it was written as — bson.A here — and keeps the modifiers alongside it.
func ExampleUpdate_Op_each() {
	u := new(good.Update).
		Op("$push", bson.M{"tags": bson.M{"$each": bson.A{"go"}, "$position": 0}}).
		Push("tags", "db")

	fmt.Println(show(u.Doc()))
	// Output:
	// {"$push":{"tags":{"$each":["go","db"],"$position":0}}}
}

// Doc is the update as built so far: log it, assert on it, or hand it to a
// driver call this package does not wrap.
func ExampleUpdate_Doc() {
	coll := db.Collection("users")

	u := good.Set(bson.M{"name": "Ada"})
	if _, err := coll.UpdateOne(ctx, bson.M{"name": "Ada"}, u.Doc()); err != nil {
		log.Fatal(err)
	}
}

// An update that would write nothing is refused where the mistake was made: the
// server takes {"$set": {}}, changes nothing and reports no error, so the write
// a caller thought they made would silently not have happened.
func ExampleUpdate_Err() {
	u := good.Set(bson.M{})

	fmt.Println(u.Err())
	fmt.Println(errors.Is(u.Err(), good.ErrEmptyUpdate))
	// Output:
	// good: Set: update has nothing to write
	// true
}

// An operator name that is not one is refused too: the driver rejects an update
// document whose first key does not begin with "$".
func ExampleUpdate_Op_badOperator() {
	u := new(good.Update).Op("set", bson.M{"name": "Ada"})

	fmt.Println(u.Err())
	fmt.Println(errors.Is(u.Err(), good.ErrBadUpdateOp))
	// Output:
	// good: Op("set"): update operator must begin with "$"
	// true
}

// Update writes to every match. MatchedCount is the count that says whether
// anything was found — an update to the value already stored modifies nothing.
func ExampleQuery_Update() {
	users := good.Coll[User](db.Collection("users"))

	res, err := users.Where("status", "=", "trial").
		Update(ctx, good.Set(bson.M{"status": "expired"}))
	if err != nil {
		log.Fatal(err)
	}
	log.Print(res.MatchedCount, res.ModifiedCount)
}

// An update document written by hand goes straight to the driver, so nothing
// here has to know about the operator you need.
func ExampleQuery_Update_raw() {
	users := good.Coll[User](db.Collection("users"))

	_, err := users.Where("status", "=", "trial").
		Update(ctx, bson.M{"$set": bson.M{"status": "expired"}})
	if err != nil {
		log.Fatal(err)
	}
}

// UpdateOne writes to one match, the first in the query's sort.
func ExampleQuery_UpdateOne() {
	jobs := good.Coll[User](db.Collection("jobs"))

	_, err := jobs.Where("status", "=", "pending").Sort("created_at").
		UpdateOne(ctx, good.Set(bson.M{"status": "running"}))
	if err != nil {
		log.Fatal(err)
	}
}

// Upsert updates the one match or inserts when there is none. The inserted
// document is built from the update and from the filter's equality conditions.
func ExampleQuery_Upsert() {
	counters := good.Coll[User](db.Collection("counters"))

	res, err := counters.Where("day", "=", "2026-08-05").Upsert(ctx, good.Inc("hits", 1))
	if err != nil {
		log.Fatal(err)
	}
	if res.UpsertedID != nil {
		log.Print("first hit of the day")
	}
}

// Replace overwrites the whole document, so every field the new one does not
// carry is lost. That is what makes it the wrong call for a partial change.
func ExampleQuery_Replace() {
	users := good.Coll[User](db.Collection("users"))

	u, err := users.Query().ID("507f1f77bcf86cd799439011").One(ctx)
	if err != nil {
		log.Fatal(err)
	}
	u.Email = "ada@example.com"

	if _, err := users.Query().ID(u.ID).Replace(ctx, u); err != nil {
		log.Fatal(err)
	}
}

// Delete removes every match.
func ExampleQuery_Delete() {
	sessions := good.Coll[User](db.Collection("sessions"))

	res, err := sessions.Where("age", "<", 0).Delete(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Print(res.DeletedCount)
}

// A write with no filter would match every document in the collection. Emptying
// a collection is a real request, so it goes through the embedded driver
// collection, where it cannot be a forgotten Where.
func ExampleQuery_Delete_unfiltered() {
	_, err := good.NewQuery[User]().Delete(context.Background())
	fmt.Println(err)
	fmt.Println(errors.Is(err, good.ErrUnfilteredWrite))

	// What to write when you mean it:
	//
	//	users.DeleteMany(ctx, bson.M{})
	//
	// Output:
	// good: Delete: write with no filter would match every document
	// true
}

// Skip and limit shape a read, and no write command takes either. A limit that
// was quietly dropped here would delete every match instead of the few asked
// for, so it is refused.
func ExampleQuery_Delete_limit() {
	q := good.NewQuery[User]().Where("status", "=", "stale").Limit(10)

	_, err := q.Delete(context.Background())
	fmt.Println(err)
	fmt.Println(errors.Is(err, good.ErrPagedWrite))
	// Output:
	// good: Delete: skip and limit do not apply to a write
	// true
}

// DeleteOne removes one match, whichever the server picks — and refuses a sorted
// query rather than pretend to honour it, since the delete command takes no sort.
func ExampleQuery_DeleteOne() {
	q := good.NewQuery[User]().Where("status", "=", "stale").Sort("-age")

	_, err := q.DeleteOne(context.Background())
	fmt.Println(err)
	fmt.Println(errors.Is(err, good.ErrSortedDelete))
	// Output:
	// good: DeleteOne: DeleteOne takes no sort
	// true
}

// Keys collects the distinct, non-zero keys of a result set, which is the first
// half of a join: one "in" query instead of one query per row. A row whose
// reference is unset contributes nothing to ask for.
func ExampleKeys() {
	posts := []Post{
		{AuthorID: oid(2)},
		{AuthorID: oid(1)},
		{AuthorID: oid(2)},
		{},
	}

	ids := good.Keys(posts, func(p Post) bson.ObjectID { return p.AuthorID })

	fmt.Println(len(ids))
	fmt.Println(show(good.NewQuery[User]().Where("_id", "in", ids).Filter()))
	// Output:
	// 2
	// {"_id":{"$in":["000000000000000000000002","000000000000000000000001"]}}
}

// By is the second half of a belongs-to join: index what came back, then read
// each parent's document off the map. A reference that resolved to nothing gives
// the zero value.
func ExampleBy() {
	authors := []User{{ID: oid(1), Name: "Ada"}, {ID: oid(2), Name: "Bob"}}

	byID := good.By(authors, func(u User) bson.ObjectID { return u.ID })

	fmt.Println(byID[oid(1)].Name)
	fmt.Printf("%q\n", byID[oid(9)].Name)
	// Output:
	// Ada
	// ""
}

// ByAll groups instead of indexing, for a has-many: the foreign key is on the
// child, so a key holds many rows. Each group keeps the order the query returned
// them in.
func ExampleByAll() {
	comments := []Comment{
		{PostID: oid(1), Body: "first"},
		{PostID: oid(2), Body: "only"},
		{PostID: oid(1), Body: "second"},
	}

	byPost := good.ByAll(comments, func(c Comment) bson.ObjectID { return c.PostID })

	fmt.Println(bodies(byPost[oid(1)]))
	fmt.Println(bodies(byPost[oid(2)]))
	fmt.Println(byPost[oid(9)] == nil)
	// Output:
	// [first second]
	// [only]
	// true
}

// The whole join, for any number of posts: two queries, both of them yours. The
// second is a query like any other, so it takes a projection, and adding a
// condition to it needs nothing from this package it does not already have.
func ExampleBy_join() {
	posts := good.Coll[Post](db.Collection("posts"))
	users := good.Coll[User](db.Collection("users"))

	found, err := posts.Where("published", "=", true).Sort("-created_at").Page(1, 20).All(ctx)
	if err != nil {
		log.Fatal(err)
	}

	ids := good.Keys(found, func(p Post) bson.ObjectID { return p.AuthorID })
	authors, err := users.Where("_id", "in", ids).Select("_id", "name").All(ctx)
	if err != nil {
		log.Fatal(err)
	}

	byID := good.By(authors, func(u User) bson.ObjectID { return u.ID })
	for i := range found {
		log.Print(found[i].Title, byID[found[i].AuthorID].Name)
	}
}
