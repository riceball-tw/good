package good_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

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
