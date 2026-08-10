package good

// An internal test, because prepend is where "caller options win" is decided
// and the assertion is on the option setters themselves — which the driver
// applies in order, last write winning. Everything else about the package is
// tested from outside, against the exported API.

import (
	"reflect"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// apply runs a list of option setters the way the driver does. It is generic
// over the options type so that One's FindOneOptions go through the same helper
// as All's FindOptions.
func apply[O any](t *testing.T, listers []options.Lister[O]) O {
	t.Helper()
	var o O
	for _, l := range listers {
		for _, set := range l.List() {
			if err := set(&o); err != nil {
				t.Fatalf("apply: %v", err)
			}
		}
	}
	return o
}

// findOpts collects what a query would send to Find, with no caller options.
func findOptsOf[T any](t *testing.T, q *Query[T]) options.FindOptions {
	t.Helper()
	mine := q.findOpts()
	if mine == nil {
		t.Fatal("findOpts: want options, got nil")
	}
	return apply(t, []options.Lister[options.FindOptions]{mine})
}

func TestQueryOptionsReachTheDriver(t *testing.T) {
	got := findOptsOf(t, NewQuery[struct{}]().
		Sort("-age", "_id").Select("name").Skip(20).Limit(10))

	want := bson.D{{Key: "age", Value: -1}, {Key: "_id", Value: 1}}
	if !reflect.DeepEqual(got.Sort, want) {
		t.Errorf("sort\ngot  %#v\nwant %#v", got.Sort, want)
	}
	if wantProj := (bson.D{{Key: "name", Value: 1}}); !reflect.DeepEqual(got.Projection, wantProj) {
		t.Errorf("projection\ngot  %#v\nwant %#v", got.Projection, wantProj)
	}
	if got.Skip == nil || *got.Skip != 20 {
		t.Errorf("skip: got %v, want 20", got.Skip)
	}
	if got.Limit == nil || *got.Limit != 10 {
		t.Errorf("limit: got %v, want 10", got.Limit)
	}
}

func TestPageBecomesSkipAndLimit(t *testing.T) {
	// Page 3 of 10 per page starts at the twenty-first document: (page-1)*perPage,
	// which is the arithmetic every caller would otherwise retype.
	got := findOptsOf(t, NewQuery[struct{}]().Sort("_id").Page(3, 10))

	if got.Skip == nil || *got.Skip != 20 {
		t.Errorf("skip: got %v, want 20", got.Skip)
	}
	if got.Limit == nil || *got.Limit != 10 {
		t.Errorf("limit: got %v, want 10", got.Limit)
	}
}

func TestCallerSortWins(t *testing.T) {
	q := NewQuery[struct{}]().Sort("-age")
	theirs := options.Find().SetSort(bson.D{{Key: "name", Value: 1}})

	got := apply(t, prepend(q.findOpts(), []options.Lister[options.FindOptions]{theirs}))

	want := bson.D{{Key: "name", Value: 1}}
	if !reflect.DeepEqual(got.Sort, want) {
		t.Errorf("caller's sort should have won\ngot  %#v\nwant %#v", got.Sort, want)
	}
}

func TestAQueryThatShapesNothingSendsNoOptions(t *testing.T) {
	// A bare query has nothing of its own to say, so the caller's options are
	// forwarded untouched and no options object is allocated.
	q := NewQuery[struct{}]().Where("age", ">=", 18)
	if got := q.findOpts(); got != nil {
		t.Errorf("findOpts: want nil, got %#v", got)
	}
	if got := q.findOneOpts(); got != nil {
		t.Errorf("findOneOpts: want nil, got %#v", got)
	}
}

func TestOneTakesSortAndSkipButNoLimit(t *testing.T) {
	// The driver's FindOne has no limit to set, so a limit on a query reaching
	// One is inert rather than an error — a Clone of a paged query still runs.
	q := NewQuery[struct{}]().Sort("-age").Select("name").Skip(1).Limit(10)
	got := apply(t, []options.Lister[options.FindOneOptions]{q.findOneOpts()})

	want := bson.D{{Key: "age", Value: -1}}
	if !reflect.DeepEqual(got.Sort, want) {
		t.Errorf("sort\ngot  %#v\nwant %#v", got.Sort, want)
	}
	if wantProj := (bson.D{{Key: "name", Value: 1}}); !reflect.DeepEqual(got.Projection, wantProj) {
		t.Errorf("projection\ngot  %#v\nwant %#v", got.Projection, wantProj)
	}
	if got.Skip == nil || *got.Skip != 1 {
		t.Errorf("skip: got %v, want 1", got.Skip)
	}
}

func TestOnlyALimitStillSendsNothingToFindOne(t *testing.T) {
	// A limit is the one thing One cannot express, so a query carrying only that
	// has nothing to say to FindOne.
	got := apply(t, []options.Lister[options.FindOneOptions]{NewQuery[struct{}]().Limit(10).findOneOpts()})

	if got.Sort != nil || got.Skip != nil || got.Projection != nil {
		t.Errorf("want nothing set, got %#v", got)
	}
}

func TestCountTakesSkipAndLimit(t *testing.T) {
	// CountOptions has both fields, so a count and the page it belongs to agree.
	q := NewQuery[struct{}]().Sort("-age").Select("name").Page(2, 20)
	got := apply(t, []options.Lister[options.CountOptions]{q.countOpts()})

	if got.Skip == nil || *got.Skip != 20 {
		t.Errorf("skip: got %v, want 20", got.Skip)
	}
	if got.Limit == nil || *got.Limit != 20 {
		t.Errorf("limit: got %v, want 20", got.Limit)
	}
}

func TestCountIgnoresTheSortAndTheProjection(t *testing.T) {
	// The count command takes neither: order cannot change how many there are,
	// and what comes back is a number rather than documents. So a query shaped
	// only by those has nothing to say to CountDocuments.
	q := NewQuery[struct{}]().Sort("-age").Select("name")
	if got := q.countOpts(); got != nil {
		t.Errorf("countOpts: want nil, got %#v", got)
	}
}

func TestPagingBackToZeroCountsEveryMatch(t *testing.T) {
	// Zero means "not set", which is how a paged query asks for the total.
	q := NewQuery[struct{}]().Sort("_id").Page(2, 20).Skip(0).Limit(0)
	if got := q.countOpts(); got != nil {
		t.Errorf("countOpts: want nil, got %#v", got)
	}
}

func TestPrependLetsTheCallerWin(t *testing.T) {
	mine := options.Find().SetProjection(bson.D{{Key: "name", Value: 1}})
	theirs := options.Find().SetProjection(bson.D{{Key: "email", Value: 1}})

	got := apply(t, prepend(mine, []options.Lister[options.FindOptions]{theirs}))

	want := bson.D{{Key: "email", Value: 1}}
	if !reflect.DeepEqual(got.Projection, want) {
		t.Errorf("caller's projection should have won\ngot  %#v\nwant %#v", got.Projection, want)
	}
}

func TestPrependKeepsWhatTheCallerDidNotSet(t *testing.T) {
	// The caller overriding one thing must not drop the rest: the query's own
	// options are still applied, they are only applied first.
	mine := options.Find().SetProjection(bson.D{{Key: "name", Value: 1}})
	theirs := options.Find().SetLimit(20)

	got := apply(t, prepend(mine, []options.Lister[options.FindOptions]{theirs}))

	want := bson.D{{Key: "name", Value: 1}}
	if !reflect.DeepEqual(got.Projection, want) {
		t.Errorf("projection\ngot  %#v\nwant %#v", got.Projection, want)
	}
	if got.Limit == nil || *got.Limit != 20 {
		t.Errorf("limit: got %v, want 20", got.Limit)
	}
}

func TestPrependLeavesTheCallersSliceAlone(t *testing.T) {
	theirs := []options.Lister[options.FindOptions]{options.Find().SetLimit(20)}

	got := prepend(options.Find().SetProjection(bson.D{{Key: "name", Value: 1}}), theirs)

	if len(got) != 2 {
		t.Fatalf("want 2 listers, got %d", len(got))
	}
	if len(theirs) != 1 || theirs[0] != got[1] {
		t.Errorf("the caller's slice was modified: %#v", theirs)
	}
}

func TestPrependWithNoCallerOptions(t *testing.T) {
	mine := options.Find().SetProjection(bson.D{{Key: "name", Value: 1}})

	got := prepend(mine, nil)

	if len(got) != 1 || got[0] != mine {
		t.Fatalf("want just the query's own, got %#v", got)
	}
}
