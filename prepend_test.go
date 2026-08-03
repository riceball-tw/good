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

// apply runs a list of option setters the way the driver does.
func apply(t *testing.T, listers []options.Lister[options.FindOptions]) options.FindOptions {
	t.Helper()
	var o options.FindOptions
	for _, l := range listers {
		for _, set := range l.List() {
			if err := set(&o); err != nil {
				t.Fatalf("apply: %v", err)
			}
		}
	}
	return o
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
