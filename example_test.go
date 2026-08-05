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
