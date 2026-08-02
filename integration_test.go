package good_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/riceball-tw/good"
)

// Run against a real server with:
//
//	make mongo-up
//	make test-integration
//
// Without GOOD_TEST_URI every test in this file skips.
func users(t *testing.T) good.Collection[User] {
	t.Helper()
	uri := os.Getenv("GOOD_TEST_URI")
	if uri == "" {
		t.Skip("set GOOD_TEST_URI to run integration tests")
	}

	ctx := context.Background()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(ctx) })

	coll := client.Database("good_test").Collection(t.Name())
	if err := coll.Drop(ctx); err != nil {
		t.Fatalf("drop: %v", err)
	}
	return good.Coll[User](coll)
}

func seed(t *testing.T, c good.Collection[User]) {
	t.Helper()
	_, err := c.InsertAll(context.Background(), []User{
		{Name: "Ada", Age: 36, Email: "ada@example.com", Tags: []string{"go"}},
		{Name: "Bob", Age: 17, Email: "bob@example.com"},
		{Name: "Cleo", Age: 42, Email: "cleo@example.com", Tags: []string{"go", "db"}},
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
}

func TestIntegrationAll(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	adults, err := c.Where("age", ">=", 18).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(adults) != 2 {
		t.Fatalf("got %+v", adults)
	}

	// An empty match decodes to an empty slice, not nil: the difference between
	// [] and null in a JSON response.
	none, err := c.Where("age", ">", 200).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if none == nil || len(none) != 0 {
		t.Fatalf("got %#v", none)
	}
}

func TestIntegrationOne(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	u, err := c.Where("email", "=", "ada@example.com").One(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u.Age != 36 {
		t.Fatalf("got %+v", u)
	}

	if _, err := c.Where("email", "=", "nobody@example.com").One(ctx); !errors.Is(err, mongo.ErrNoDocuments) {
		t.Fatalf("want mongo.ErrNoDocuments, got %v", err)
	}
}

func TestIntegrationRangeOnOneFieldMerges(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// The merged form {"age": {"$gte": 18, "$lt": 40}} must mean what it reads
	// like on a real server, not only in the unit test.
	got, err := c.Where("age", ">=", 18).Where("age", "<", 40).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "Ada" {
		t.Fatalf("got %+v", got)
	}
}

func TestIntegrationRepeatedOperatorFallsBackToAndAndStillRuns(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// The $and fallback has to produce a filter the server accepts.
	got, err := c.Where("age", ">", 18).Where("age", ">", 40).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "Cleo" {
		t.Fatalf("got %+v", got)
	}
}

func TestIntegrationCallerOptionsAreForwarded(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// Anything this package does not wrap is one argument away.
	got, err := c.Query().All(ctx, options.Find().SetLimit(2))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestIntegrationNativeDriverStillWorks(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// The driver collection is embedded: every native method is untouched.
	if _, err := c.InsertOne(ctx, User{Name: "Eve", Age: 25}); err != nil {
		t.Fatal(err)
	}
	cur, err := c.Find(ctx, bson.M{"name": "Eve"})
	got, err := good.Decode[User](ctx, cur, err)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
}
