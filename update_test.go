package good_test

import (
	"errors"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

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
