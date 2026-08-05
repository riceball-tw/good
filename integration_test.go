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

// names is what an ordering assertion is really about.
func names(us []User) []string {
	out := make([]string, 0, len(us))
	for _, u := range us {
		out = append(out, u.Name)
	}
	return out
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

func TestIntegrationEmptyFilterMatchesEveryDocument(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// Documented: Query() starts with an empty filter, which matches every
	// document. Only a real server can say whether that is true.
	got, err := c.Query().All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
}

func TestIntegrationInsertAllEmptySliceWritesNothing(t *testing.T) {
	ctx := context.Background()
	c := users(t)

	// The error itself is pinned without a server by TestInsertAllRejectsAnEmptySlice;
	// what needs one is the other half of the contract — that the rejected call
	// left the collection alone.
	if _, err := c.InsertAll(ctx, []User{}); !errors.Is(err, mongo.ErrEmptySlice) {
		t.Fatalf("want mongo.ErrEmptySlice, got %v", err)
	}
	got, err := c.Query().All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestIntegrationInsertAllReturnsTheInsertedIDs(t *testing.T) {
	ctx := context.Background()
	c := users(t)

	docs := []User{{Name: "Ada"}, {Name: "Bob"}}
	res, err := c.InsertAll(ctx, docs)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.InsertedIDs) != len(docs) {
		t.Fatalf("want %d ids, got %+v", len(docs), res.InsertedIDs)
	}

	// The copy into []any is by value, so the caller's slice keeps its zero IDs
	// rather than picking up the ones the driver generated.
	for i, u := range docs {
		if !u.ID.IsZero() {
			t.Errorf("docs[%d] was modified: %+v", i, u)
		}
	}
}

func TestIntegrationAllPassesADriverErrorThrough(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// Filter() hands out the query's own map, so a caller can put something in
	// it that only the server can reject. That error is the caller's to see.
	q := c.Query()
	q.Filter()["$nonsense"] = 1
	got, err := q.All(ctx)
	if err == nil {
		t.Fatalf("want a server error, got %+v", got)
	}
	if got != nil {
		t.Errorf("want no slice on error, got %#v", got)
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

func TestIntegrationIDFindsTheDocument(t *testing.T) {
	ctx := context.Background()
	c := users(t)

	res, err := c.InsertAll(ctx, []User{{Name: "Ada", Age: 36}})
	if err != nil {
		t.Fatal(err)
	}
	oid, ok := res.InsertedIDs[0].(bson.ObjectID)
	if !ok {
		t.Fatalf("want an ObjectID, got %T", res.InsertedIDs[0])
	}

	// The hex string is what a URL or a JSON body carries, and it is the whole
	// point of the method that it needs no conversion here.
	u, err := c.Query().ID(oid.Hex()).One(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u.Name != "Ada" {
		t.Fatalf("got %+v", u)
	}

	// An id that is well formed but stored nowhere is a normal no-match, not an
	// error about the id.
	if _, err := c.Query().ID("507f191e810c19729de860ea").One(ctx); !errors.Is(err, mongo.ErrNoDocuments) {
		t.Fatalf("want mongo.ErrNoDocuments, got %v", err)
	}
}

func TestIntegrationTheUnconvertedHexStringMatchesNothing(t *testing.T) {
	ctx := context.Background()
	c := users(t)

	res, err := c.InsertAll(ctx, []User{{Name: "Ada", Age: 36}})
	if err != nil {
		t.Fatal(err)
	}
	oid := res.InsertedIDs[0].(bson.ObjectID)

	// The premise ID exists for, and only a server can confirm it: matching the
	// hex string against a stored ObjectID is a legal filter that the server
	// accepts, runs, and answers with nothing. No error says the types differ.
	err = c.FindOne(ctx, bson.M{"_id": oid.Hex()}).Err()
	if !errors.Is(err, mongo.ErrNoDocuments) {
		t.Fatalf("want mongo.ErrNoDocuments, got %v", err)
	}
}

func TestIntegrationAStringIDGoesThroughWhere(t *testing.T) {
	ctx := context.Background()
	c := users(t)

	// The documented alternative for a collection whose _id really is a string.
	// Inserted through the embedded collection because the test struct's _id is
	// an ObjectID, and read back without it for the same reason.
	if _, err := c.InsertOne(ctx, bson.M{"_id": "user-42", "name": "Dee"}); err != nil {
		t.Fatal(err)
	}

	u, err := c.Where("_id", "=", "user-42").Omit("_id").One(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u.Name != "Dee" {
		t.Fatalf("got %+v", u)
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

func TestIntegrationOneCallerOptionsAreForwarded(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// One takes FindOneOptions the same way All takes FindOptions: without the
	// sort it would be Ada, the first inserted.
	got, err := c.Query().One(ctx, options.FindOne().SetSort(bson.D{{Key: "age", Value: 1}}))
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Bob" {
		t.Fatalf("got %+v", got)
	}
}

func TestIntegrationAndCoexistsWithAMergedFieldDoc(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// {"age": {"$gt": 18, "$lt": 40}, "$and": [{"age": {"$gt": 21}}]} — the
	// shape a shared filter plus a per-request filter produces. The server has
	// to read it as all three conditions ANDed: only Ada (36) qualifies.
	q := c.Where("age", ">", 18).Where("age", ">", 21).Where("age", "<", 40)
	got, err := q.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "Ada" {
		t.Fatalf("filter %v gave %+v", q.Filter(), got)
	}
}

func TestIntegrationSelectReturnsOnlyTheNamedFields(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	got, err := c.Where("name", "=", "Ada").Select("name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	if got[0].Name != "Ada" || got[0].Age != 0 || got[0].Email != "" {
		t.Errorf("only name should have come back: %+v", got[0])
	}
	// _id is returned unless it is omitted.
	if got[0].ID.IsZero() {
		t.Errorf("_id should still be there: %+v", got[0])
	}
}

func TestIntegrationOmitDropsTheNamedFields(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	got, err := c.Where("name", "=", "Ada").Omit("email", "_id").One(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Email != "" || !got.ID.IsZero() {
		t.Errorf("email and _id should be gone: %+v", got)
	}
	if got.Name != "Ada" || got.Age != 36 {
		t.Errorf("everything else should be there: %+v", got)
	}
}

func TestIntegrationOmitIDAlongsideSelectIsAcceptedByTheServer(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// The one exception to MongoDB's inclusion/exclusion rule, and the reason
	// Omit("_id") is let through the build-time check. Only the server can say
	// the exception is real — including that the two _id entries collapse into
	// one, since a projection with a repeated key is rejected.
	got, err := c.Where("name", "=", "Ada").Select("name", "_id").Omit("_id").One(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Ada" || !got.ID.IsZero() || got.Age != 0 {
		t.Errorf("want name only: %+v", got)
	}
}

func TestIntegrationCallerProjectionWinsOverTheQuerys(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// The query's options are applied first, so the caller's replace them
	// rather than merging — which is also why the mixed-projection error the
	// server would raise never happens here.
	got, err := c.Where("name", "=", "Ada").Select("name").All(ctx,
		options.Find().SetProjection(bson.D{{Key: "email", Value: 1}}))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	if got[0].Email != "ada@example.com" || got[0].Name != "" {
		t.Errorf("caller projection should have won: %+v", got[0])
	}

	one, err := c.Where("name", "=", "Ada").Select("name").One(ctx,
		options.FindOne().SetProjection(bson.D{{Key: "email", Value: 1}}))
	if err != nil {
		t.Fatal(err)
	}
	if one.Email != "ada@example.com" || one.Name != "" {
		t.Errorf("caller projection should have won: %+v", one)
	}
}

func TestIntegrationSortOrdersOnTheServer(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// Insertion order is Ada, Bob, Cleo, so an age sort has to move them.
	got, err := c.Query().Sort("-age").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Cleo", "Ada", "Bob"})

	// A tie on the primary key is what proves the second key is secondary, and
	// that the order the keys were named is the order the server sorts by.
	if _, err := c.InsertAll(ctx, []User{{Name: "Ann", Age: 36}}); err != nil {
		t.Fatal(err)
	}
	got, err = c.Query().Sort("-age", "name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Cleo", "Ada", "Ann", "Bob"})

	got, err = c.Query().Sort("-age", "-name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Cleo", "Ann", "Ada", "Bob"})
}

func TestIntegrationPage(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// Three documents, two per page: page 2 is Cleo alone.
	got, err := c.Query().Sort("name").Page(2, 2).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Cleo"})

	// Past the end is an empty result, not an error.
	got, err = c.Query().Sort("name").Page(3, 2).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestIntegrationOneHonoursSortAndSkip(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// The second name in order, which is what makes Skip on One worth having.
	got, err := c.Query().Sort("name").Skip(1).One(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Bob" {
		t.Fatalf("got %+v", got)
	}
}

func TestIntegrationCallerSortWinsOverTheQuerys(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	got, err := c.Query().Sort("-age").All(ctx,
		options.Find().SetSort(bson.D{{Key: "age", Value: 1}}))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Bob", "Ada", "Cleo"})
}

func TestIntegrationKeysetPagingWalksEveryDocumentOnce(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// The alternative the MongoDB manual recommends over a growing skip, and the
	// reason this package ships no cursor-paging API: Where, Sort and Limit are
	// already it. Two at a time over three documents, no overlap and no gap.
	var walked []string
	var last any
	for {
		q := c.Query().Sort("_id").Limit(2)
		if last != nil {
			q = q.Where("_id", ">", last)
		}
		page, err := q.All(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		walked = append(walked, names(page)...)
		last = page[len(page)-1].ID
	}
	eq(t, walked, []string{"Ada", "Bob", "Cleo"})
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
