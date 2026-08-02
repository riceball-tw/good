package good_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/riceball-tw/good"
)

type User struct {
	ID    bson.ObjectID `bson:"_id,omitempty"`
	Name  string        `bson:"name"`
	Age   int           `bson:"age"`
	Email string        `bson:"email"`
	Tags  []string      `bson:"tags,omitempty"`
}

func q() *good.Query[User] { return good.NewQuery[User]() }

func eq(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\ngot  %#v\nwant %#v", got, want)
	}
}

func TestWhereOperators(t *testing.T) {
	tests := []struct {
		name  string
		build func() *good.Query[User]
		want  bson.M
	}{
		{
			"equality is a bare value, as a hand-written filter would be",
			func() *good.Query[User] { return q().Where("status", "=", "active") },
			bson.M{"status": "active"},
		},
		{
			"== is equality too",
			func() *good.Query[User] { return q().Where("status", "==", "active") },
			bson.M{"status": "active"},
		},
		{
			"eq as a word",
			func() *good.Query[User] { return q().Where("status", "eq", "active") },
			bson.M{"status": "active"},
		},
		{
			"not equal",
			func() *good.Query[User] { return q().Where("status", "!=", "banned") },
			bson.M{"status": bson.M{"$ne": "banned"}},
		},
		{
			"not equal, SQL spelling",
			func() *good.Query[User] { return q().Where("status", "<>", "banned") },
			bson.M{"status": bson.M{"$ne": "banned"}},
		},
		{
			"greater than",
			func() *good.Query[User] { return q().Where("age", ">", 18) },
			bson.M{"age": bson.M{"$gt": 18}},
		},
		{
			"greater or equal",
			func() *good.Query[User] { return q().Where("age", ">=", 18) },
			bson.M{"age": bson.M{"$gte": 18}},
		},
		{
			"less than",
			func() *good.Query[User] { return q().Where("age", "<", 65) },
			bson.M{"age": bson.M{"$lt": 65}},
		},
		{
			"less or equal",
			func() *good.Query[User] { return q().Where("age", "<=", 65) },
			bson.M{"age": bson.M{"$lte": 65}},
		},
		{
			"word aliases for comparisons",
			func() *good.Query[User] { return q().Where("age", "gte", 18) },
			bson.M{"age": bson.M{"$gte": 18}},
		},
		{
			"in",
			func() *good.Query[User] { return q().Where("role", "in", []string{"admin", "owner"}) },
			bson.M{"role": bson.M{"$in": []string{"admin", "owner"}}},
		},
		{
			"nin",
			func() *good.Query[User] { return q().Where("role", "nin", []string{"banned"}) },
			bson.M{"role": bson.M{"$nin": []string{"banned"}}},
		},
		{
			"not in, spelled as two words",
			func() *good.Query[User] { return q().Where("role", "not in", []string{"banned"}) },
			bson.M{"role": bson.M{"$nin": []string{"banned"}}},
		},
		{
			"case and surrounding spaces are forgiven",
			func() *good.Query[User] { return q().Where("age", "  GTE ", 18) },
			bson.M{"age": bson.M{"$gte": 18}},
		},
		{
			"two fields are joined with AND",
			func() *good.Query[User] {
				return q().Where("age", ">=", 18).Where("status", "=", "active")
			},
			bson.M{"age": bson.M{"$gte": 18}, "status": "active"},
		},
		{
			"a dotted path reaches into a subdocument",
			func() *good.Query[User] { return q().Where("address.city", "=", "Taipei") },
			bson.M{"address.city": "Taipei"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			built := tt.build()
			if err := built.Err(); err != nil {
				t.Fatalf("unexpected build error: %v", err)
			}
			eq(t, built.Filter(), tt.want)
		})
	}
}

func TestUnknownOperatorIsAnError(t *testing.T) {
	built := q().Where("age", "bogus", 1)
	if !errors.Is(built.Err(), good.ErrBadOperator) {
		t.Fatalf("want ErrBadOperator, got %v", built.Err())
	}

	// The message names the package once, and says which call went wrong.
	msg := built.Err().Error()
	if !strings.HasPrefix(msg, "good: ") {
		t.Errorf("message should start with the package name: %q", msg)
	}
	if strings.Count(msg, "good: ") != 1 {
		t.Errorf("package name repeated: %q", msg)
	}
	if !strings.Contains(msg, `"bogus"`) {
		t.Errorf("message should quote the offending operator: %q", msg)
	}
}

func TestUnknownOperatorDoesNotFallBackToEquality(t *testing.T) {
	// The filter must not gain a condition from a rejected operator: a query
	// that runs with the wrong filter is worse than one that refuses to run.
	eq(t, q().Where("age", "bogus", 1).Filter(), bson.M{})
}

func TestWhereRejectsEmptyField(t *testing.T) {
	for _, field := range []string{"", "   ", "\t"} {
		built := q().Where(field, "=", 1)
		if !errors.Is(built.Err(), good.ErrEmptyField) {
			t.Errorf("Where(%q): want ErrEmptyField, got %v", field, built.Err())
		}
	}
}

func TestFirstBuildErrorWins(t *testing.T) {
	built := q().Where("age", "bogus", 1).Where("", "=", 2)
	if !errors.Is(built.Err(), good.ErrBadOperator) {
		t.Fatalf("want the first error to stick, got %v", built.Err())
	}
}

func TestQueryIsMutable(t *testing.T) {
	// Documented contract: chaining mutates and returns the same query, like the
	// driver's own options builders.
	base := q().Where("age", ">=", 18)
	same := base.Where("status", "=", "active")
	if base != same {
		t.Fatal("Where should return the same query")
	}
	eq(t, base.Filter(), bson.M{"age": bson.M{"$gte": 18}, "status": "active"})
}

// ---------------------------------------------------------------------------
// two conditions on one field
// ---------------------------------------------------------------------------

func TestSameFieldCompatibleOperatorsShareOneDocument(t *testing.T) {
	built := q().Where("age", ">=", 18).Where("age", "<", 65)
	eq(t, built.Filter(), bson.M{"age": bson.M{"$gte": 18, "$lt": 65}})
}

func TestSameFieldRepeatedOperatorFallsBackToAnd(t *testing.T) {
	// {"age": {"$gt": 18, "$gt": 21}} is not expressible, and dropping one of
	// them would silently widen the query.
	built := q().Where("age", ">", 18).Where("age", ">", 21)
	eq(t, built.Filter(), bson.M{
		"age":  bson.M{"$gt": 18},
		"$and": []any{bson.M{"age": bson.M{"$gt": 21}}},
	})
}

func TestSameFieldEqualityFallsBackToAnd(t *testing.T) {
	// An equality is a bare value, so there is no operator document to merge
	// into — in either order.
	t.Run("equality first", func(t *testing.T) {
		built := q().Where("age", "=", 20).Where("age", ">=", 18)
		eq(t, built.Filter(), bson.M{
			"age":  20,
			"$and": []any{bson.M{"age": bson.M{"$gte": 18}}},
		})
	})
	t.Run("equality second", func(t *testing.T) {
		built := q().Where("age", ">=", 18).Where("age", "=", 20)
		eq(t, built.Filter(), bson.M{
			"age":  bson.M{"$gte": 18},
			"$and": []any{bson.M{"age": 20}},
		})
	})
}

func TestSameFieldThirdConditionAppendsToTheSameAnd(t *testing.T) {
	built := q().
		Where("age", ">", 18).
		Where("age", ">", 21).
		Where("age", ">", 30)
	eq(t, built.Filter(), bson.M{
		"age": bson.M{"$gt": 18},
		"$and": []any{
			bson.M{"age": bson.M{"$gt": 21}},
			bson.M{"age": bson.M{"$gt": 30}},
		},
	})
}

func TestEqualityToADocumentIsNotMergedInto(t *testing.T) {
	// {"pref": {"theme": "dark"}} matches that exact subdocument. Merging a
	// second condition into it would change what it means, so the newcomer goes
	// to $and instead.
	built := q().
		Where("pref", "=", bson.M{"theme": "dark"}).
		Where("pref", "!=", nil)
	eq(t, built.Filter(), bson.M{
		"pref": bson.M{"theme": "dark"},
		"$and": []any{bson.M{"pref": bson.M{"$ne": nil}}},
	})
}

// ---------------------------------------------------------------------------
// terminal methods without a collection
// ---------------------------------------------------------------------------

func TestTerminalWithoutCollection(t *testing.T) {
	ctx := context.Background()

	if _, err := q().All(ctx); !errors.Is(err, good.ErrNoCollection) {
		t.Errorf("All: want ErrNoCollection, got %v", err)
	}
	if _, err := q().One(ctx); !errors.Is(err, good.ErrNoCollection) {
		t.Errorf("One: want ErrNoCollection, got %v", err)
	}

	_, err := q().All(ctx)
	if msg := err.Error(); !strings.HasPrefix(msg, "good: ") {
		t.Errorf("message should name the package: %q", msg)
	}
}

func TestTerminalReportsTheBuildError(t *testing.T) {
	// A build error outranks the missing collection: it is the one the caller
	// can fix.
	_, err := q().Where("age", "bogus", 1).All(context.Background())
	if !errors.Is(err, good.ErrBadOperator) {
		t.Fatalf("want ErrBadOperator, got %v", err)
	}
}

func TestDecodePassesTheCursorErrorThrough(t *testing.T) {
	want := errors.New("find failed")
	got, err := good.Decode[User](context.Background(), nil, want)
	if !errors.Is(err, want) {
		t.Fatalf("want the original error, got %v", err)
	}
	if got != nil {
		t.Errorf("want no slice on error, got %#v", got)
	}
}
