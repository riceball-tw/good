package good_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/riceball-tw/good"
)

// ---------------------------------------------------------------------------
// the Update builder
// ---------------------------------------------------------------------------

func TestUpdateOperators(t *testing.T) {
	for _, tt := range []struct {
		name string
		got  *good.Update
		want bson.M
	}{
		{"Set", good.Set(bson.M{"name": "Ada"}), bson.M{"$set": bson.M{"name": "Ada"}}},
		{
			"SetOnInsert",
			good.SetOnInsert(bson.M{"created_at": 1}),
			bson.M{"$setOnInsert": bson.M{"created_at": 1}},
		},
		{"Unset", good.Unset("a", "b"), bson.M{"$unset": bson.M{"a": "", "b": ""}}},
		{"Inc", good.Inc("hits", 1), bson.M{"$inc": bson.M{"hits": 1}}},
		{"Inc negative", good.Inc("stock", -2), bson.M{"$inc": bson.M{"stock": -2}}},
		{
			"Mul",
			new(good.Update).Mul("price", 2),
			bson.M{"$mul": bson.M{"price": 2}},
		},
		{"Min", new(good.Update).Min("low", 3), bson.M{"$min": bson.M{"low": 3}}},
		{"Max", new(good.Update).Max("high", 9), bson.M{"$max": bson.M{"high": 9}}},
		{
			"Rename",
			new(good.Update).Rename("old", "new"),
			bson.M{"$rename": bson.M{"old": "new"}},
		},
		{
			"CurrentDate",
			new(good.Update).CurrentDate("updated_at"),
			bson.M{"$currentDate": bson.M{"updated_at": true}},
		},
		{"Push one value", good.Push("tags", "go"), bson.M{"$push": bson.M{"tags": "go"}}},
		{
			"Push several values",
			good.Push("tags", "go", "db"),
			bson.M{"$push": bson.M{"tags": bson.M{"$each": []any{"go", "db"}}}},
		},
		{
			"AddToSet",
			new(good.Update).AddToSet("tags", "go"),
			bson.M{"$addToSet": bson.M{"tags": "go"}},
		},
		{
			"Pull a value",
			new(good.Update).Pull("tags", "draft"),
			bson.M{"$pull": bson.M{"tags": "draft"}},
		},
		{
			"Pull a condition",
			new(good.Update).Pull("scores", bson.M{"$lt": 60}),
			bson.M{"$pull": bson.M{"scores": bson.M{"$lt": 60}}},
		},
		{
			"PullAll",
			new(good.Update).PullAll("tags", "a", "b"),
			bson.M{"$pullAll": bson.M{"tags": []any{"a", "b"}}},
		},
		{"PopFirst", new(good.Update).PopFirst("q"), bson.M{"$pop": bson.M{"q": -1}}},
		{"PopLast", new(good.Update).PopLast("q"), bson.M{"$pop": bson.M{"q": 1}}},
		{
			"PushSlice alone forces an empty $each",
			new(good.Update).PushSlice("log", -100),
			bson.M{"$push": bson.M{"log": bson.M{"$each": []any{}, "$slice": -100}}},
		},
		{
			"PushSort alone forces an empty $each",
			new(good.Update).PushSort("scores", -1),
			bson.M{"$push": bson.M{"scores": bson.M{"$each": []any{}, "$sort": -1}}},
		},
		{
			"PushPosition alone forces an empty $each",
			new(good.Update).PushPosition("q", 0),
			bson.M{"$push": bson.M{"q": bson.M{"$each": []any{}, "$position": 0}}},
		},
		{
			"Op keeps an operator this package has no method for",
			new(good.Update).Op("$bit", bson.M{"flags": bson.M{"or": 4}}),
			bson.M{"$bit": bson.M{"flags": bson.M{"or": 4}}},
		},
		{
			"several operators in one update",
			good.Set(bson.M{"name": "Ada"}).Inc("version", 1),
			bson.M{"$set": bson.M{"name": "Ada"}, "$inc": bson.M{"version": 1}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.got.Err(); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			eq(t, tt.got.Doc(), tt.want)
		})
	}
}

func TestZeroValueUpdateIsReadyToUse(t *testing.T) {
	// The reason Update is a struct with pointer receivers rather than a bson.M:
	// on a map, a method called on the nil zero value has to return a new map,
	// and a caller who ignores the return silently loses the call.
	var u good.Update
	u.Inc("version", 1).CurrentDate("updated_at")
	eq(t, u.Doc(), bson.M{
		"$inc":         bson.M{"version": 1},
		"$currentDate": bson.M{"updated_at": true},
	})
}

func TestUpdateIsUnsetUntilAskedFor(t *testing.T) {
	var u good.Update
	if u.Doc() != nil {
		t.Errorf("want nil until something is set, got %#v", u.Doc())
	}
	if err := u.Err(); err != nil {
		t.Errorf("want no error, got %v", err)
	}
}

func TestTwoCallsForOneOperatorShareItsDocument(t *testing.T) {
	u := good.Set(bson.M{"name": "Ada"}).Set(bson.M{"age": 36})
	eq(t, u.Doc(), bson.M{"$set": bson.M{"name": "Ada", "age": 36}})
}

func TestSettingOneFieldTwiceKeepsTheLastValue(t *testing.T) {
	// $set is an assignment, so the later one is what the caller meant.
	u := good.Set(bson.M{"name": "Ada"}).Set(bson.M{"name": "Grace"})
	eq(t, u.Doc(), bson.M{"$set": bson.M{"name": "Grace"}})
}

func TestArrayValuesAccumulateAcrossCalls(t *testing.T) {
	// MongoDB allows one entry per field per operator, so overwriting the
	// earlier call would drop values with no error at all. Pushing twice means
	// pushing both.
	for _, tt := range []struct {
		name string
		got  *good.Update
		want bson.M
	}{
		{
			"two single pushes",
			good.Push("tags", "go").Push("tags", "db"),
			bson.M{"$push": bson.M{"tags": bson.M{"$each": []any{"go", "db"}}}},
		},
		{
			"a push onto an existing $each",
			good.Push("tags", "go", "db").Push("tags", "mongo"),
			bson.M{"$push": bson.M{"tags": bson.M{"$each": []any{"go", "db", "mongo"}}}},
		},
		{
			"AddToSet accumulates too",
			new(good.Update).AddToSet("tags", "go").AddToSet("tags", "db"),
			bson.M{"$addToSet": bson.M{"tags": bson.M{"$each": []any{"go", "db"}}}},
		},
		{
			"PullAll concatenates, with no $each",
			new(good.Update).PullAll("tags", "a").PullAll("tags", "b", "c"),
			bson.M{"$pullAll": bson.M{"tags": []any{"a", "b", "c"}}},
		},
		{
			"a different field keeps its own entry",
			good.Push("tags", "go").Push("roles", "admin"),
			bson.M{"$push": bson.M{"tags": "go", "roles": "admin"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			eq(t, tt.got.Doc(), tt.want)
		})
	}
}

func TestAccumulatingOntoAValueOpPutThere(t *testing.T) {
	// $pullAll holds a plain array, so a single value written through Op becomes
	// the first element rather than being replaced.
	u := new(good.Update).
		Op("$pullAll", bson.M{"tags": "go"}).
		PullAll("tags", "db")
	eq(t, u.Doc(), bson.M{"$pullAll": bson.M{"tags": []any{"go", "db"}}})
}

func TestAccumulatingKeepsTheModifiersAlongsideEach(t *testing.T) {
	// $position and friends only arrive through Op, and appending to the $each
	// they sit next to must not throw them away.
	u := new(good.Update).
		Op("$push", bson.M{"tags": bson.M{"$each": []any{"go"}, "$position": 0}}).
		Push("tags", "db")
	eq(t, u.Doc(), bson.M{"$push": bson.M{"tags": bson.M{
		"$each":     []any{"go", "db"},
		"$position": 0,
	}}})
}

func TestAccumulatingOntoAnyArrayShapeOpPutThere(t *testing.T) {
	// Op takes the document as the caller wrote it, and bson.A is the shape the
	// driver's own documentation uses. A type switch on []any misses it, and the
	// operator document then became element 0 of a new $each: the values already
	// there turned into {"$each": [{"$each": [...]}, "db"]}, which the server
	// stores as a nested array with no error.
	for _, tt := range []struct {
		name string
		got  *good.Update
		want bson.M
	}{
		{
			"$each as a bson.A",
			new(good.Update).
				Op("$push", bson.M{"tags": bson.M{"$each": bson.A{"go"}}}).
				Push("tags", "db"),
			bson.M{"$push": bson.M{"tags": bson.M{"$each": []any{"go", "db"}}}},
		},
		{
			"$each as a typed slice",
			new(good.Update).
				Op("$addToSet", bson.M{"tags": bson.M{"$each": []string{"go"}}}).
				AddToSet("tags", "db"),
			bson.M{"$addToSet": bson.M{"tags": bson.M{"$each": []any{"go", "db"}}}},
		},
		{
			"$pullAll as a bson.A",
			new(good.Update).
				Op("$pullAll", bson.M{"tags": bson.A{"go"}}).
				PullAll("tags", "db"),
			bson.M{"$pullAll": bson.M{"tags": []any{"go", "db"}}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			eq(t, tt.got.Doc(), tt.want)
		})
	}
}

func TestAccumulatingOntoAnEachInABsonD(t *testing.T) {
	// The same document in the other shape Op takes. The modifiers keep their
	// places, since the key order is the caller's.
	u := new(good.Update).
		Op("$push", bson.M{"tags": bson.D{
			{Key: "$each", Value: bson.A{"go"}},
			{Key: "$position", Value: 0},
		}}).
		Push("tags", "db")
	eq(t, u.Doc(), bson.M{"$push": bson.M{"tags": bson.D{
		{Key: "$each", Value: []any{"go", "db"}},
		{Key: "$position", Value: 0},
	}}})
}

func TestAccumulatingDoesNotWriteIntoTheCallersArray(t *testing.T) {
	// merge's rule: this package writes only into containers it built itself, and
	// the array under $each came from the caller.
	have := bson.A{"go"}
	doc := bson.M{"tags": bson.M{"$each": have}}
	new(good.Update).Op("$push", doc).Push("tags", "db")
	eq(t, have, bson.A{"go"})
}

func TestPushModifiersComposeWithPushInEitherOrder(t *testing.T) {
	// $slice needs $each next to it, and Push and PushSlice each build it if the
	// other has not yet, so which one runs first must not matter.
	for _, tt := range []struct {
		name string
		got  *good.Update
	}{
		{"modifier before Push", new(good.Update).PushSlice("log", -2).Push("log", "a", "b", "c")},
		{"Push before modifier", new(good.Update).Push("log", "a", "b", "c").PushSlice("log", -2)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			eq(t, tt.got.Doc(), bson.M{"$push": bson.M{"log": bson.M{
				"$each":  []any{"a", "b", "c"},
				"$slice": -2,
			}}})
		})
	}
}

func TestPushSliceCalledTwiceKeepsTheLaterValue(t *testing.T) {
	u := new(good.Update).PushSlice("log", -100).PushSlice("log", -5)
	eq(t, u.Doc(), bson.M{"$push": bson.M{"log": bson.M{"$each": []any{}, "$slice": -5}}})
}

func TestAllThreePushModifiersTogether(t *testing.T) {
	u := new(good.Update).
		Push("scores", 7).
		PushPosition("scores", 0).
		PushSort("scores", -1).
		PushSlice("scores", -10)
	eq(t, u.Doc(), bson.M{"$push": bson.M{"scores": bson.M{
		"$each":     []any{7},
		"$position": 0,
		"$sort":     -1,
		"$slice":    -10,
	}}})
}

func TestPushOfASliceIsOneElement(t *testing.T) {
	// One value is one element, whatever that value is. Documented, because the
	// alternative reading is the one people expect.
	u := good.Push("tags", []string{"go", "db"})
	eq(t, u.Doc(), bson.M{"$push": bson.M{"tags": []string{"go", "db"}}})
}

func TestUpdateRejectsAnOperatorWithoutDollar(t *testing.T) {
	u := new(good.Update).Op("set", bson.M{"name": "Ada"})
	if !errors.Is(u.Err(), good.ErrBadUpdateOp) {
		t.Fatalf("want ErrBadUpdateOp, got %v", u.Err())
	}
	if u.Doc() != nil {
		t.Errorf("a rejected operator must not be written: %#v", u.Doc())
	}
	if msg := u.Err().Error(); msg != `good: Op("set"): `+good.ErrBadUpdateOp.Error() {
		t.Errorf("unexpected message shape: %q", msg)
	}
}

func TestUpdateRejectsEmptyAndReservedFieldNames(t *testing.T) {
	for _, tt := range []struct {
		name string
		got  *good.Update
		want error
	}{
		{"Set blank", good.Set(bson.M{" ": 1}), good.ErrEmptyField},
		{"Set reserved", good.Set(bson.M{"$x": 1}), good.ErrReservedField},
		{"Inc blank", good.Inc("", 1), good.ErrEmptyField},
		{"Inc reserved", good.Inc("$x", 1), good.ErrReservedField},
		{"Unset blank", good.Unset(""), good.ErrEmptyField},
		{"Unset reserved", good.Unset("$x"), good.ErrReservedField},
		{"Push blank", good.Push("", "a"), good.ErrEmptyField},
		{"Push reserved", good.Push("$x", "a"), good.ErrReservedField},
		{
			"PullAll reserved",
			new(good.Update).PullAll("$x", "a"),
			good.ErrReservedField,
		},
		{"PushSlice blank", new(good.Update).PushSlice("", -1), good.ErrEmptyField},
		{"PushSlice reserved", new(good.Update).PushSlice("$x", -1), good.ErrReservedField},
		{"PushSort reserved", new(good.Update).PushSort("$x", -1), good.ErrReservedField},
		{"PushPosition reserved", new(good.Update).PushPosition("$x", 0), good.ErrReservedField},
		{"Rename from", new(good.Update).Rename("$x", "ok"), good.ErrReservedField},
		{"Rename to", new(good.Update).Rename("ok", "$x"), good.ErrReservedField},
		{
			"CurrentDate reserved",
			new(good.Update).CurrentDate("$x"),
			good.ErrReservedField,
		},
		{"Op reserved", new(good.Update).Op("$bit", bson.M{"$x": 1}), good.ErrReservedField},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !errors.Is(tt.got.Err(), tt.want) {
				t.Fatalf("want %v, got %v", tt.want, tt.got.Err())
			}
			if tt.got.Doc() != nil {
				t.Errorf("a rejected field must not be written: %#v", tt.got.Doc())
			}
			msg := tt.got.Err().Error()
			if strings.Count(msg, "good: ") != 1 {
				t.Errorf("package name repeated: %q", msg)
			}
		})
	}
}

func TestUpdateRejectsAnOperatorWithNothingToWrite(t *testing.T) {
	// An operator with nothing under it is a write that does not happen. The
	// server takes it and reports a match with no modification, so the mistake
	// is refused here, where the call that made it can be named.
	for _, tt := range []struct {
		name string
		got  *good.Update
	}{
		{"Set with no fields", good.Set(bson.M{})},
		{"Set with a nil map", good.Set(nil)},
		{"Unset with no fields", good.Unset()},
		{"CurrentDate with no fields", new(good.Update).CurrentDate()},
		{"Push with no values", good.Push("tags")},
		{"AddToSet with no values", new(good.Update).AddToSet("tags")},
		{"PullAll with no values", new(good.Update).PullAll("tags")},
		{"Op with no fields", new(good.Update).Op("$bit", bson.M{})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !errors.Is(tt.got.Err(), good.ErrEmptyUpdate) {
				t.Fatalf("want ErrEmptyUpdate, got %v", tt.got.Err())
			}
			if tt.got.Doc() != nil {
				t.Errorf("nothing should have been written: %#v", tt.got.Doc())
			}
		})
	}
}

func TestUpdateFirstErrorWins(t *testing.T) {
	u := good.Set(bson.M{"$x": 1}).Inc("", 1)
	if !errors.Is(u.Err(), good.ErrReservedField) {
		t.Errorf("want the first error, got %v", u.Err())
	}
}

func TestUpdateDoesNotWriteIntoTheCallersMap(t *testing.T) {
	// The same ownership rule as the filter: the containers belong to the
	// update, so a caller can reuse the map it passed in.
	fields := bson.M{"name": "Ada"}
	u := good.Set(fields).Inc("version", 1)

	fields["age"] = 36
	eq(t, u.Doc(), bson.M{"$set": bson.M{"name": "Ada"}, "$inc": bson.M{"version": 1}})

	// And the other way round: building on the update leaves the caller's map
	// as it was.
	u.Set(bson.M{"email": "ada@example.com"})
	eq(t, fields, bson.M{"name": "Ada", "age": 36})
}

func TestUpdateDoesNotAliasTheCallersSlice(t *testing.T) {
	values := []any{"go", "db"}
	u := good.Push("tags", values...)
	values[0] = "rust"
	eq(t, u.Doc(), bson.M{"$push": bson.M{"tags": bson.M{"$each": []any{"go", "db"}}}})
}

func TestUpdateDocIsTheUpdatesOwnMap(t *testing.T) {
	u := good.Set(bson.M{"name": "Ada"})
	u.Doc()["$bit"] = bson.M{"flags": bson.M{"or": 4}}
	eq(t, u.Doc(), bson.M{
		"$set": bson.M{"name": "Ada"},
		"$bit": bson.M{"flags": bson.M{"or": 4}},
	})
}

// ---------------------------------------------------------------------------
// write terminals
// ---------------------------------------------------------------------------

// writes runs every write terminal on a query built by fn, so a rule that holds
// for all of them is asserted for all of them.
func writes(t *testing.T, fn func() *good.Query[User]) map[string]error {
	t.Helper()
	ctx := context.Background()
	u := good.Set(bson.M{"name": "Ada"})

	out := map[string]error{}
	_, out["Update"] = fn().Update(ctx, u)
	_, out["UpdateOne"] = fn().UpdateOne(ctx, u)
	_, out["Upsert"] = fn().Upsert(ctx, u)
	_, out["Replace"] = fn().Replace(ctx, User{Name: "Ada"})
	_, out["Delete"] = fn().Delete(ctx)
	_, out["DeleteOne"] = fn().DeleteOne(ctx)
	return out
}

func wantAll(t *testing.T, errs map[string]error, want error) {
	t.Helper()
	for call, err := range errs {
		if !errors.Is(err, want) {
			t.Errorf("%s: want %v, got %v", call, want, err)
		}
	}
}

func TestWriteTerminalWithoutCollection(t *testing.T) {
	// Reported last, once there is nothing wrong with the query itself.
	wantAll(t, writes(t, func() *good.Query[User] { return q().Where("name", "=", "Ada") }),
		good.ErrNoCollection)
}

func TestWriteRefusalsOutrankTheMissingCollection(t *testing.T) {
	// The order is "what the caller can fix in the chain, first" — the same
	// reason a build error outranks the missing collection on a read. It is also
	// what makes NewQuery enough to test a write path.
	wantAll(t, writes(t, q), good.ErrUnfilteredWrite)
	wantAll(t, writes(t, func() *good.Query[User] {
		return q().Where("name", "=", "Ada").Limit(10)
	}), good.ErrPagedWrite)
}

func TestWriteTerminalReportsTheBuildError(t *testing.T) {
	// A build error outranks every write refusal: this query has an empty filter
	// too, and the operator typo is the cause of it.
	wantAll(t, writes(t, func() *good.Query[User] {
		return q().Where("age", "bogus", 1)
	}), good.ErrBadOperator)
}

func TestWriteRefusesAnEmptyFilter(t *testing.T) {
	// Writing to every document in the collection is a real request, but not one
	// worth being a forgotten Where away.
	wantAll(t, writes(t, q), good.ErrUnfilteredWrite)
}

func TestWriteRefusesSkipAndLimit(t *testing.T) {
	// No write command takes either, so honouring the query as written is
	// impossible; ignoring a limit on a Delete is how ten documents become all
	// of them.
	for _, tt := range []struct {
		name  string
		shape func(*good.Query[User]) *good.Query[User]
	}{
		{"Limit", func(q *good.Query[User]) *good.Query[User] { return q.Limit(10) }},
		{"Skip", func(q *good.Query[User]) *good.Query[User] { return q.Skip(10) }},
		{"Page", func(q *good.Query[User]) *good.Query[User] {
			return q.Sort("name").Page(2, 20)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wantAll(t, writes(t, func() *good.Query[User] {
				return tt.shape(q().Where("name", "=", "Ada"))
			}), good.ErrPagedWrite)
		})
	}
}

func TestUnsortedPageIsReportedBeforeThePagedWrite(t *testing.T) {
	// Page without a sort is the error the caller has to fix either way, and it
	// comes from Err() like every other build error.
	_, err := q().Where("name", "=", "Ada").Page(2, 20).Delete(context.Background())
	if !errors.Is(err, good.ErrUnsortedPage) {
		t.Errorf("want ErrUnsortedPage, got %v", err)
	}
}

func TestDeleteOneRefusesASortedQuery(t *testing.T) {
	// The delete command takes no sort, so the server would remove whichever
	// document it liked while the call reads as "delete the newest".
	_, err := q().Where("name", "=", "Ada").Sort("-age").DeleteOne(context.Background())
	if !errors.Is(err, good.ErrSortedDelete) {
		t.Fatalf("want ErrSortedDelete, got %v", err)
	}
	if msg := err.Error(); msg != "good: DeleteOne: "+good.ErrSortedDelete.Error() {
		t.Errorf("unexpected message shape: %q", msg)
	}
}

func TestWriteTerminalReportsTheUpdateError(t *testing.T) {
	// An error made while building the update surfaces from the terminal, the
	// same way one made while building the query does — and with one "good: ".
	ctx := context.Background()
	bad := good.Set(bson.M{"$x": 1})

	for call, err := range map[string]error{
		"Update":    first(q().Where("name", "=", "Ada").Update(ctx, bad)),
		"UpdateOne": first(q().Where("name", "=", "Ada").UpdateOne(ctx, bad)),
		"Upsert":    first(q().Where("name", "=", "Ada").Upsert(ctx, bad)),
	} {
		if !errors.Is(err, good.ErrReservedField) {
			t.Errorf("%s: want ErrReservedField, got %v", call, err)
		}
		if strings.Count(err.Error(), "good: ") != 1 {
			t.Errorf("%s: package name repeated: %q", call, err.Error())
		}
	}
}

func TestWriteTerminalRefusesAnEmptyUpdate(t *testing.T) {
	ctx := context.Background()
	var empty good.Update

	_, err := q().Where("name", "=", "Ada").UpdateOne(ctx, &empty)
	if !errors.Is(err, good.ErrEmptyUpdate) {
		t.Fatalf("want ErrEmptyUpdate, got %v", err)
	}
	if msg := err.Error(); msg != "good: UpdateOne: "+good.ErrEmptyUpdate.Error() {
		t.Errorf("unexpected message shape: %q", msg)
	}
}

func TestWriteTerminalTakesAnUpdateByValue(t *testing.T) {
	// var u good.Update; u.Set(...) leaves the caller holding a value, not a
	// pointer, and passing it must work rather than marshalling to nothing.
	var u good.Update
	u.Set(bson.M{"$x": 1})

	_, err := q().Where("name", "=", "Ada").UpdateOne(context.Background(), u)
	if !errors.Is(err, good.ErrReservedField) {
		t.Errorf("want the update's own error, got %v", err)
	}
}

func TestRawUpdateReachesTheDriverUntouched(t *testing.T) {
	// A hand-written update document is the escape hatch, so it is not checked
	// here: an empty one is the driver's error to give, not ErrEmptyUpdate.
	c := offline(t)
	_, err := c.Where("name", "=", "Ada").UpdateOne(context.Background(), bson.M{})
	if errors.Is(err, good.ErrEmptyUpdate) {
		t.Fatalf("want the driver's error, got ours: %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "update document") {
		t.Errorf("want the driver's update-document error, got %v", err)
	}
}

func TestUpsertPassesTheDriverOption(t *testing.T) {
	// No server needed to see that Upsert is UpdateOne plus one option: the
	// caller's own option is applied after ours, so setting it false wins and
	// the two calls become the same call.
	c := offline(t)
	ctx := context.Background()
	u := good.Set(bson.M{"name": "Ada"})

	// Both reach for a server, which is not there; what matters is that neither
	// is rejected by this package.
	for _, err := range []error{
		first(c.Where("name", "=", "Ada").Upsert(ctx, u)),
		first(c.Where("name", "=", "Ada").Upsert(ctx, u, options.UpdateOne().SetUpsert(false))),
	} {
		if err == nil {
			t.Fatal("want a driver error, got nil")
		}
		for _, ours := range []error{
			good.ErrEmptyUpdate, good.ErrUnfilteredWrite, good.ErrPagedWrite,
		} {
			if errors.Is(err, ours) {
				t.Errorf("rejected by this package: %v", err)
			}
		}
	}
}

// first is for the two-result terminals, where only the error is under test.
func first[R any](_ R, err error) error { return err }
