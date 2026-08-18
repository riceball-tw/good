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
	return collection[User](t, t.Name())
}

// collection is the same, for a test that needs a second document type: a join
// is two collections, so one named per side.
func collection[T any](t *testing.T, name string) good.Collection[T] {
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

	coll := client.Database("good_test").Collection(name)
	if err := coll.Drop(ctx); err != nil {
		t.Fatalf("drop: %v", err)
	}
	return good.Coll[T](coll)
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

// ---------------------------------------------------------------------------
// string matching
// ---------------------------------------------------------------------------

// seedText adds the names the quoting operators are interesting on: one with
// regex metacharacters in it, and one that differs only by case.
func seedText(t *testing.T, c good.Collection[User]) {
	t.Helper()
	_, err := c.InsertAll(context.Background(), []User{
		{Name: "C++ programmer", Email: "cpp@example.org"},
		{Name: "ada lovelace", Email: "ada@example.net"},
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
}

func TestIntegrationStringOperators(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)
	seedText(t, c)

	cases := []struct {
		op, pattern string
		want        []string
	}{
		// Unanchored and case-insensitive: Ada and ada lovelace both match.
		{"contains", "ad", []string{"Ada", "ada lovelace"}},
		{"starts with", "ada", []string{"Ada", "ada lovelace"}},
		{"ends with", "lace", []string{"ada lovelace"}},
		{"like", "%love%", []string{"ada lovelace"}},
		{"like", "ada", []string{"Ada"}},                // anchored, so an exact match
		{"like", "_da", []string{"Ada"}},                // _ is exactly one character
		{"contains", "C++", []string{"C++ programmer"}}, // quoted, so it is a search
	}

	for _, tt := range cases {
		got, err := c.Where("name", tt.op, tt.pattern).Sort("name").All(ctx)
		if err != nil {
			t.Fatalf("%s %q: %v", tt.op, tt.pattern, err)
		}
		eq(t, names(got), tt.want)
	}
}

func TestIntegrationQuotedPatternIsNotAProgram(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)
	seedText(t, c)

	// Unquoted, ".*" matches every name. Quoted, it is a full stop followed by
	// an asterisk, and nothing here has one.
	n, err := c.Where("name", "contains", ".*").Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("got %d matches, want 0", n)
	}

	// The same term through the raw operator is a program the caller did not
	// mean to write: "C++" is a possessive run of Cs, which the server accepts
	// and which also finds Cleo. Legal, run, wrong rows — the failure this
	// package refuses everywhere else.
	got, err := c.Where("name", "regex", "C++").Sort("name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"C++ programmer", "Cleo"})

	quoted, err := c.Where("name", "contains", "C++").Sort("name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(quoted), []string{"C++ programmer"})

	// And a term the server will not compile at all is an error from the query
	// rather than a search: an unbalanced bracket is what a user types.
	if _, err := c.Where("name", "regex", "C(").All(ctx); err == nil {
		t.Error(`raw regex: want the server's error for "C(", got none`)
	}
	if _, err := c.Where("name", "contains", "C(").All(ctx); err != nil {
		t.Errorf("contains: quoted, it is a search, not a pattern: %v", err)
	}
}

func TestIntegrationRegexKeepsTheCallersFlags(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)
	seedText(t, c)

	// No "i" is added, so a raw pattern is case-sensitive: only the lowercase
	// name matches.
	got, err := c.Where("name", "regex", "^ada").Sort("name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"ada lovelace"})

	// Flags go in as a bson.Regex, which the server accepts only because this
	// package adds no $options key beside it.
	got, err = c.Where("name", "regex", bson.Regex{Pattern: "^ada", Options: "i"}).
		Sort("name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Ada", "ada lovelace"})
}

func TestIntegrationTwoStringConditionsOnOneField(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)
	seedText(t, c)

	// The second goes under $and rather than overwriting the first, and the
	// server applies both.
	got, err := c.Where("name", "starts with", "a").Where("name", "ends with", "lace").
		Sort("name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"ada lovelace"})
}

func TestIntegrationEmptyPatternMatchesEveryStringField(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// Documented rather than refused: every string contains the empty string,
	// so a blank search box is a filter that matches the lot.
	n, err := c.Where("name", "contains", "").Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("got %d, want 3", n)
	}

	// But it is still a condition on the field: a document whose field is not a
	// string does not match it. tags is an array on two of the three.
	n, err = c.Where("tags", "contains", "").Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("tags: got %d, want 2", n)
	}
}

// ---------------------------------------------------------------------------
// counting
// ---------------------------------------------------------------------------

func TestIntegrationCount(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	n, err := c.Where("age", ">=", 18).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("filtered: got %d, want 2", n)
	}

	// An empty filter counts the collection, accurately.
	n, err = c.Query().Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("unfiltered: got %d, want 3", n)
	}
}

func TestIntegrationCountHonoursSkipAndLimit(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// Three documents, two per page: page 2 holds one, so the count of the page
	// and the page itself agree.
	n, err := c.Query().Sort("name").Page(2, 2).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("page 2: got %d, want 1", n)
	}

	// Past the end is zero, not an error.
	n, err = c.Query().Sort("name").Page(3, 2).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("page 3: got %d, want 0", n)
	}
}

func TestIntegrationPagingBackToZeroCountsEveryMatch(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// The total of an already-paged query, which is what a pager needs.
	q := c.Query().Sort("name").Page(2, 2)
	n, err := q.Skip(0).Limit(0).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("got %d, want 3", n)
	}
}

func TestIntegrationCountCallerOptionsAreForwarded(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	n, err := c.Query().Limit(3).Count(ctx, options.Count().SetLimit(1))
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("got %d, want 1", n)
	}
}

func TestIntegrationExists(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	ok, err := c.Where("name", "=", "Ada").Exists(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Error("Ada: want true")
	}

	// Nothing matched is (false, nil): the driver's ErrNoDocuments is an answer
	// here, not a failure.
	ok, err = c.Where("name", "=", "Nobody").Exists(ctx)
	if err != nil {
		t.Fatalf("want no error, got %v", err)
	}
	if ok {
		t.Error("Nobody: want false")
	}
}

func TestIntegrationExistsIgnoresThePaging(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// Page 5 of 20 holds nothing, and Exists still answers the question it is
	// named for: does anything match at all.
	ok, err := c.Query().Sort("name").Page(5, 20).Exists(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Error("want true")
	}

	// "Is there anything on this page" is the number's job.
	n, err := c.Query().Sort("name").Page(5, 20).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("page 5: got %d, want 0", n)
	}
}

func TestIntegrationExistsPassesARealErrorThrough(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// Only ErrNoDocuments becomes (false, nil). Anything else must reach the
	// caller, or an unreachable server would read as "nothing matched".
	q := c.Query()
	q.Filter()["$nonsense"] = 1
	ok, err := q.Exists(ctx)
	if err == nil {
		t.Fatalf("want a server error, got %t", ok)
	}
	if ok {
		t.Errorf("want false on error, got %t", ok)
	}
}

// ---------------------------------------------------------------------------
// writing
// ---------------------------------------------------------------------------

// one is the document assertions in this section read back.
func one(t *testing.T, c good.Collection[User], name string) User {
	t.Helper()
	u, err := c.Where("name", "=", name).One(context.Background())
	if err != nil {
		t.Fatalf("read back %q: %v", name, err)
	}
	return u
}

func TestIntegrationUpdateOne(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.Where("name", "=", "Ada").
		UpdateOne(ctx, good.Set(bson.M{"email": "ada@work.example"}).Inc("age", 1))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, res.MatchedCount, int64(1))
	eq(t, res.ModifiedCount, int64(1))

	ada := one(t, c, "Ada")
	eq(t, ada.Email, "ada@work.example")
	eq(t, ada.Age, 37)
}

func TestIntegrationUpdateManyCounts(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.Where("age", ">=", 18).Update(ctx, good.Set(bson.M{"email": "x@y.z"}))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, res.MatchedCount, int64(2))
	eq(t, res.ModifiedCount, int64(2))
}

func TestIntegrationAMatchedUpdateCanModifyNothing(t *testing.T) {
	// Why MatchedCount is the count that answers "was it there": setting a field
	// to the value it already holds modifies nothing, and reading ModifiedCount
	// as "found" would turn that into a 404.
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.Where("name", "=", "Ada").Update(ctx, good.Set(bson.M{"age": 36}))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, res.MatchedCount, int64(1))
	eq(t, res.ModifiedCount, int64(0))
}

func TestIntegrationUpdateOneHonoursTheSort(t *testing.T) {
	// MongoDB 8.0 and up take a sort on updateOne, which is what makes "update
	// the oldest" one call rather than a read followed by a write.
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	if _, err := c.Where("age", ">", 0).Sort("-age").
		UpdateOne(ctx, good.Set(bson.M{"email": "eldest@example.com"})); err != nil {
		t.Fatal(err)
	}
	eq(t, one(t, c, "Cleo").Email, "eldest@example.com")
	eq(t, one(t, c, "Ada").Email, "ada@example.com")
}

func TestIntegrationSortedUpdateManyRuns(t *testing.T) {
	// A sort on a write that touches every match means nothing, so it is
	// documented and ignored rather than refused — the query still runs.
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.Where("age", ">", 0).Sort("-age").
		Update(ctx, good.Set(bson.M{"email": "all@example.com"}))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, res.MatchedCount, int64(3))
}

func TestIntegrationUpsertInsertsWhenNothingMatches(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.Where("name", "=", "Dora").
		Upsert(ctx, good.Inc("age", 1).SetOnInsert(bson.M{"email": "dora@example.com"}))
	if err != nil {
		t.Fatal(err)
	}
	if res.UpsertedID == nil {
		t.Fatalf("want an inserted id, got %+v", res)
	}

	// The insert is built from the update and from the filter's equality
	// conditions, which is where the name comes from.
	dora := one(t, c, "Dora")
	eq(t, dora.Age, 1)
	eq(t, dora.Email, "dora@example.com")
}

func TestIntegrationUpsertUpdatesWhenSomethingMatches(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.Where("name", "=", "Ada").
		Upsert(ctx, good.Inc("age", 1).SetOnInsert(bson.M{"email": "never@example.com"}))
	if err != nil {
		t.Fatal(err)
	}
	if res.UpsertedID != nil {
		t.Errorf("want an update, got an insert: %+v", res)
	}
	eq(t, res.MatchedCount, int64(1))

	ada := one(t, c, "Ada")
	eq(t, ada.Age, 37)
	eq(t, ada.Email, "ada@example.com") // SetOnInsert did not fire
}

func TestIntegrationUpsertCallerOptionWins(t *testing.T) {
	// Caller options are applied after this package's, so switching upsert off
	// turns Upsert back into UpdateOne.
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.Where("name", "=", "Dora").
		Upsert(ctx, good.Set(bson.M{"age": 1}), options.UpdateOne().SetUpsert(false))
	if err != nil {
		t.Fatal(err)
	}
	if res.UpsertedID != nil {
		t.Errorf("caller's option lost: %+v", res)
	}
	eq(t, res.MatchedCount, int64(0))
}

func TestIntegrationReplaceDropsAbsentFields(t *testing.T) {
	// Replacement is not a partial change: every field the new document does not
	// carry is written as the zero value of T, or dropped where the struct tag
	// says omitempty.
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	if _, err := c.Where("name", "=", "Ada").Replace(ctx, User{Name: "Ada"}); err != nil {
		t.Fatal(err)
	}
	ada := one(t, c, "Ada")
	eq(t, ada.Age, 0)
	eq(t, ada.Email, "")
	eq(t, ada.Tags, []string(nil))
}

func TestIntegrationReplaceHonoursTheSort(t *testing.T) {
	// Replace takes a sort for the same reason UpdateOne does: it writes one
	// document, so which one it writes has to be sayable.
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	if _, err := c.Where("age", ">", 0).Sort("-age").
		Replace(ctx, User{Name: "Eldest"}); err != nil {
		t.Fatal(err)
	}

	left, err := c.Query().Sort("name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(left), []string{"Ada", "Bob", "Eldest"}) // Cleo, at 42, was replaced
}

func TestIntegrationDeleteCounts(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.Where("age", ">=", 18).Delete(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, res.DeletedCount, int64(2))

	left, err := c.Where("age", ">", 0).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(left), []string{"Bob"})
}

func TestIntegrationDeleteOneRemovesOne(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.Where("age", ">=", 18).DeleteOne(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, res.DeletedCount, int64(1))
}

func TestIntegrationPushAccumulatesOnTheServer(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	if _, err := c.Where("name", "=", "Ada").
		UpdateOne(ctx, good.Push("tags", "db").Push("tags", "mongo")); err != nil {
		t.Fatal(err)
	}
	eq(t, one(t, c, "Ada").Tags, []string{"go", "db", "mongo"})
}

func TestIntegrationAnEmptyOperatorIsASilentNoOp(t *testing.T) {
	// Why ErrEmptyUpdate is a refusal and not a passthrough: the server does not
	// mind {"$set": {}} at all. It matches the document, writes nothing, and
	// reports no error — so a handler whose field map came out empty would answer
	// "saved" having saved nothing. The raw document gets here through the
	// escape hatch, which is not checked.
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.Where("name", "=", "Ada").UpdateOne(ctx, bson.M{"$set": bson.M{}})
	if err != nil {
		t.Fatalf("the server used to reject this; it no longer does: %v", err)
	}
	eq(t, res.MatchedCount, int64(1))
	eq(t, res.ModifiedCount, int64(0))
}

func TestIntegrationTheServerRejectsTheFieldNamesBuildTimeRefuses(t *testing.T) {
	// Why ErrEmptyField and ErrReservedField reach into an update document: both
	// shapes are ones the server refuses, so refusing them a round trip earlier
	// costs nothing. Measured against mongo:8:
	//
	//	{"$set": {"$x": 1}} → The dollar ($) prefixed field '$x' in '$x' is not
	//	                      allowed in the context of an update's replacement document
	//	{"$set": {"":   1}} → An empty update path is not valid
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	for _, tt := range []struct {
		name   string
		update bson.M
	}{
		{"a reserved field name", bson.M{"$set": bson.M{"$x": 1}}},
		{"an empty field name", bson.M{"$set": bson.M{"": 1}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := c.Where("name", "=", "Ada").UpdateOne(ctx, tt.update)
			if err == nil {
				t.Fatal("want the server's rejection, got nil")
			}
			t.Logf("server says: %v", err)
		})
	}
}

func TestIntegrationEmptyingACollectionGoesThroughTheDriver(t *testing.T) {
	// ErrUnfilteredWrite costs no capability: the embedded collection is one
	// call away, and typing it is the point.
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	res, err := c.DeleteMany(ctx, bson.M{})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, res.DeletedCount, int64(3))

	left, err := c.Query().All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, left, []User{})
}

// ---------------------------------------------------------------------------
// composition
// ---------------------------------------------------------------------------

func TestIntegrationArrayAndMetaOperators(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	for _, tt := range []struct {
		field, op string
		value     any
		want      []string
	}{
		{"tags", "all", []string{"go", "db"}, []string{"Cleo"}},
		{"tags", "size", 1, []string{"Ada"}},
		{"tags", "exists", true, []string{"Ada", "Cleo"}},
		{"tags", "exists", false, []string{"Bob"}}, // Bob's slice is omitempty
		{"age", "type", "int", []string{"Ada", "Bob", "Cleo"}},
		{"age", "mod", []int{2, 0}, []string{"Ada", "Cleo"}}, // 36 and 42 are even
		{"tags", "elemMatch", bson.M{"$eq": "db"}, []string{"Cleo"}},
	} {
		got, err := c.Where(tt.field, tt.op, tt.value).Sort("name").All(ctx)
		if err != nil {
			t.Fatalf("%s %s: %v", tt.field, tt.op, err)
		}
		eq(t, names(got), tt.want)
	}
}

func TestIntegrationExistsTruthinessIsWhyTheBoolIsRequired(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// What ErrBadExists is for. MongoDB reads the value of $exists for
	// truthiness, in BSON terms rather than Go or JavaScript ones, so the string
	// "false" and the empty string both mean "has the field".
	for _, v := range []any{"false", "", 1} {
		cur, err := c.Find(ctx, bson.M{"tags": bson.M{"$exists": v}})
		got, err := good.Decode[User](ctx, cur, err)
		if err != nil {
			t.Fatalf("$exists %#v: %v", v, err)
		}
		if len(got) != 2 {
			t.Errorf("$exists %#v: got %v, want the two documents that have tags", v, names(got))
		}
	}

	// The operator answers the question that was asked instead.
	got, err := c.Where("tags", "exists", false).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Bob"})
}

func TestIntegrationDollarPassthroughRunsOnTheServer(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	got, err := c.Where("age", "$not", bson.M{"$gt": 18}).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Bob"})

	// Two passthrough operators on one field share the field document, which is
	// what the operators that must travel together need.
	got, err = c.Where("age", "$gt", 18).Where("age", "$lt", 40).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Ada"})
}

func TestIntegrationAMisspeltDollarOperatorIsTheServersError(t *testing.T) {
	// The trade the sigil makes: a word is checked in the chain, a $-name is not
	// checked at all, so its typo comes back from mongo:8 as
	// "unknown operator: $gtee".
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	_, err := c.Where("age", "$gtee", 18).All(ctx)
	if err == nil {
		t.Fatal("want the server's rejection, got nil")
	}
	t.Logf("server says: %v", err)
}

func TestIntegrationAnyOfRunsAndBothAnyOfsAreInForce(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	got, err := c.Query().AnyOf(
		bson.M{"name": "Ada"},
		bson.M{"name": "Bob"},
	).Sort("name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Ada", "Bob"})

	// (Ada or Bob) and (Ada or Cleo) is Ada. The second AnyOf is under $and, and
	// the server applies both — an overwriting AnyOf would answer Ada and Cleo.
	got, err = c.Query().
		AnyOf(bson.M{"name": "Ada"}, bson.M{"name": "Bob"}).
		AnyOf(bson.M{"name": "Ada"}, bson.M{"name": "Cleo"}).
		Sort("name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Ada"})
}

func TestIntegrationAnEmptyAnyOfIsRefusedForAReason(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// Hand-written, the two shapes ErrEmptyOr refuses. An empty branch list is a
	// server error; a branch of {} quietly returns the whole collection, and it
	// would pass the empty-filter check a write terminal makes.
	if _, err := c.Find(ctx, bson.M{"$or": []any{}}); err == nil {
		t.Error("want the server's rejection of an empty $or, got nil")
	} else {
		t.Logf("server says: %v", err)
	}

	cur, err := c.Find(ctx, bson.M{"$or": []any{bson.M{}}})
	got, err := good.Decode[User](ctx, cur, err)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Errorf("an empty branch matched %d of 3", len(got))
	}
}

func TestIntegrationRawBranchesAllSurviveALaterCollision(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// A bson.A read as one opaque branch would build {"$and": [[...]]}, which the
	// server rejects. Every branch has to arrive as a branch, and every condition
	// has to be applied: Ada alone is over 18, under 40 and tagged go.
	got, err := c.Query().
		Raw(bson.M{"$and": bson.A{bson.M{"tags": "go"}}}).
		Where("age", ">", 18).
		Where("age", "<", 40).
		All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Ada"})
}

func TestIntegrationNestedAndRuns(t *testing.T) {
	ctx := context.Background()
	c := users(t)
	seed(t, c)

	// An $and handed to a query that already has one is nested rather than
	// flattened, on the grounds that AND inside AND means the same thing. This is
	// the server agreeing.
	got, err := c.Query().
		Where("age", ">", 18).
		Where("age", ">", 21).
		Raw(bson.M{"$and": bson.A{bson.M{"tags": "db"}}}).
		All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(got), []string{"Cleo"})
}

func TestIntegrationCompoundCursorPageWalksEveryDocumentOnce(t *testing.T) {
	ctx := context.Background()
	c := users(t)

	// Ages repeat, so age alone cannot be a cursor: a page boundary inside a run
	// of ties would either repeat a document or skip one. _id breaks the tie, and
	// the two cases — a smaller age, or the same age and a bigger id — are what
	// AnyOf is for.
	if _, err := c.InsertAll(ctx, []User{
		{Name: "Ada", Age: 30}, {Name: "Bob", Age: 30},
		{Name: "Cleo", Age: 20}, {Name: "Dan", Age: 40},
		{Name: "Eve", Age: 40},
	}); err != nil {
		t.Fatal(err)
	}

	var walked []string
	var last *User
	for {
		q := c.Query().Sort("-age", "_id").Limit(2)
		if last != nil {
			q = q.AnyOf(
				bson.M{"age": bson.M{"$lt": last.Age}},
				bson.M{"age": last.Age, "_id": bson.M{"$gt": last.ID}},
			)
		}
		page, err := q.All(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		walked = append(walked, names(page)...)
		last = &page[len(page)-1]
	}

	// Descending by age, ties in insertion order, every document exactly once.
	eq(t, walked, []string{"Dan", "Eve", "Ada", "Bob", "Cleo"})
}

// TestIntegrationJoin walks both shapes of a join against a real server: the
// foreign key on the parent (Post.AuthorID, resolved with By) and on the child
// (Comment.PostID, resolved with ByAll). Three collections, three queries, for
// any number of rows.
func TestIntegrationJoin(t *testing.T) {
	ctx := context.Background()
	postsC := collection[Post](t, t.Name()+".posts")
	usersC := collection[User](t, t.Name()+".users")
	commentsC := collection[Comment](t, t.Name()+".comments")

	ada, bob := oid(1), oid(2)
	if _, err := usersC.InsertAll(ctx, []User{
		{ID: ada, Name: "Ada", Email: "ada@example.com"},
		{ID: bob, Name: "Bob", Email: "bob@example.com"},
	}); err != nil {
		t.Fatal(err)
	}

	// Two of Ada's, one of Bob's, and one whose author reference was never set.
	if _, err := postsC.InsertAll(ctx, []Post{
		{ID: oid(11), AuthorID: ada, Title: "a"},
		{ID: oid(12), AuthorID: bob, Title: "b"},
		{ID: oid(13), AuthorID: ada, Title: "c"},
		{ID: oid(14), Title: "d"},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := commentsC.InsertAll(ctx, []Comment{
		{PostID: oid(11), Body: "one"},
		{PostID: oid(12), Body: "two"},
		{PostID: oid(11), Body: "three"},
	}); err != nil {
		t.Fatal(err)
	}

	posts, err := postsC.Query().Sort("title").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, len(posts), 4)

	// Belongs-to: three posts share two authors, and the fourth asks for none,
	// so one query fetches two documents.
	authorIDs := good.Keys(posts, func(p Post) bson.ObjectID { return p.AuthorID })
	eq(t, authorIDs, []bson.ObjectID{ada, bob})

	authors, err := usersC.Where("_id", "in", authorIDs).Select("_id", "name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, len(authors), 2)

	byID := good.By(authors, func(u User) bson.ObjectID { return u.ID })
	var authorOf []string
	for _, p := range posts {
		authorOf = append(authorOf, p.Title+":"+byID[p.AuthorID].Name)
	}
	// The post with no author reference resolves to the zero User, not to
	// whichever document the server happened to return first.
	eq(t, authorOf, []string{"a:Ada", "b:Bob", "c:Ada", "d:"})

	// Select really did project: an unasked-for field is empty, so the join does
	// not drag the whole document over just because it is a join.
	eq(t, byID[ada].Email, "")

	// Has-many: the key is on the child, so one query fetches every comment of
	// every post on the page, and ByAll keeps the query's own order per group.
	postIDs := good.Keys(posts, func(p Post) bson.ObjectID { return p.ID })
	comments, err := commentsC.Where("post_id", "in", postIDs).Sort("body").All(ctx)
	if err != nil {
		t.Fatal(err)
	}

	byPost := good.ByAll(comments, func(c Comment) bson.ObjectID { return c.PostID })
	eq(t, bodies(byPost[oid(11)]), []string{"one", "three"})
	eq(t, bodies(byPost[oid(12)]), []string{"two"})
	eq(t, byPost[oid(13)], []Comment(nil))
}
