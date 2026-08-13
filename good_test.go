package good_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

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
			"all",
			func() *good.Query[User] { return q().Where("tags", "all", []string{"go", "db"}) },
			bson.M{"tags": bson.M{"$all": []string{"go", "db"}}},
		},
		{
			"size",
			func() *good.Query[User] { return q().Where("tags", "size", 2) },
			bson.M{"tags": bson.M{"$size": 2}},
		},
		{
			"exists",
			func() *good.Query[User] { return q().Where("email", "exists", false) },
			bson.M{"email": bson.M{"$exists": false}},
		},
		{
			"type",
			func() *good.Query[User] { return q().Where("age", "type", "int") },
			bson.M{"age": bson.M{"$type": "int"}},
		},
		{
			"mod",
			func() *good.Query[User] { return q().Where("age", "mod", []int{4, 0}) },
			bson.M{"age": bson.M{"$mod": []int{4, 0}}},
		},
		{
			"elemMatch, with the server's own spelling supplied",
			func() *good.Query[User] {
				return q().Where("scores", "elemMatch", bson.M{"$gt": 80})
			},
			bson.M{"scores": bson.M{"$elemMatch": bson.M{"$gt": 80}}},
		},
		{
			"elem match, spelled as two words",
			func() *good.Query[User] {
				return q().Where("scores", "elem match", bson.M{"$gt": 80})
			},
			bson.M{"scores": bson.M{"$elemMatch": bson.M{"$gt": 80}}},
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

func TestStringOperators(t *testing.T) {
	tests := []struct {
		name  string
		build func() *good.Query[User]
		want  bson.M
	}{
		{
			"contains is unanchored, and case is ignored",
			func() *good.Query[User] { return q().Where("name", "contains", "bo") },
			bson.M{"name": bson.M{"$regex": "bo", "$options": "i"}},
		},
		{
			"starts with anchors at the front",
			func() *good.Query[User] { return q().Where("name", "starts with", "Ada") },
			bson.M{"name": bson.M{"$regex": "^Ada", "$options": "i"}},
		},
		{
			"startswith as one word",
			func() *good.Query[User] { return q().Where("name", "startswith", "Ada") },
			bson.M{"name": bson.M{"$regex": "^Ada", "$options": "i"}},
		},
		{
			"ends with anchors at the back, and quotes the dot",
			func() *good.Query[User] { return q().Where("email", "ends with", ".org") },
			bson.M{"email": bson.M{"$regex": `\.org$`, "$options": "i"}},
		},
		{
			"endswith as one word",
			func() *good.Query[User] { return q().Where("email", "endswith", ".org") },
			bson.M{"email": bson.M{"$regex": `\.org$`, "$options": "i"}},
		},
		{
			"case and spaces are forgiven, as for every other operator",
			func() *good.Query[User] { return q().Where("name", "  Starts With ", "Ada") },
			bson.M{"name": bson.M{"$regex": "^Ada", "$options": "i"}},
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

func TestStringOperatorsQuoteTheirPattern(t *testing.T) {
	// The whole point of them: a search term is user input, and unquoted it is a
	// program. ".*" is a full stop followed by an asterisk, not everything.
	eq(t, q().Where("name", "contains", ".*").Filter(),
		bson.M{"name": bson.M{"$regex": `\.\*`, "$options": "i"}})

	// A pattern that would not even compile as a regex is an ordinary search.
	eq(t, q().Where("name", "contains", "C++").Filter(),
		bson.M{"name": bson.M{"$regex": `C\+\+`, "$options": "i"}})

	// Including the anchors, which would otherwise fight the ones added here.
	eq(t, q().Where("name", "starts with", "^a").Filter(),
		bson.M{"name": bson.M{"$regex": `^\^a`, "$options": "i"}})
}

func TestLikeTranslatesOnlyItsOwnWildcards(t *testing.T) {
	// % is any run, _ is any single character, and everything else is a literal:
	// the b in "bo_b" stays a b.
	eq(t, q().Where("name", "like", "%bo_b%").Filter(),
		bson.M{"name": bson.M{"$regex": `^.*bo.b.*$`, "$options": "i"}})

	// A regex metacharacter in a LIKE pattern is a literal too.
	eq(t, q().Where("name", "like", "a.b").Filter(),
		bson.M{"name": bson.M{"$regex": `^a\.b$`, "$options": "i"}})

	// Anchored at both ends, so a pattern with no wildcards is an exact match
	// rather than a substring search wearing LIKE syntax.
	eq(t, q().Where("name", "like", "bob").Filter(),
		bson.M{"name": bson.M{"$regex": `^bob$`, "$options": "i"}})
}

func TestRegexIsPassedThroughRaw(t *testing.T) {
	// No $options key: the flags are the caller's, and adding "i" here would
	// make the escape hatch a pattern the caller did not write.
	eq(t, q().Where("name", "regex", "^a.*z$").Filter(),
		bson.M{"name": bson.M{"$regex": "^a.*z$"}})

	// Which is what makes bson.Regex work — the server rejects it beside an
	// $options key.
	re := bson.Regex{Pattern: "^a", Options: "i"}
	eq(t, q().Where("name", "regex", re).Filter(), bson.M{"name": bson.M{"$regex": re}})
}

func TestStringOperatorsNeedAString(t *testing.T) {
	// Formatting the value instead would quote the result and search for it:
	// a legal filter that runs and matches nothing.
	for _, op := range []string{"contains", "starts with", "ends with", "like"} {
		built := q().Where("name", op, bson.M{"$gt": 3})
		if !errors.Is(built.Err(), good.ErrBadPattern) {
			t.Errorf("%s: want ErrBadPattern, got %v", op, built.Err())
		}
		eq(t, built.Filter(), bson.M{})
	}

	// The message names the offending call and the type that was handed to it.
	msg := q().Where("name", "contains", 42).Err().Error()
	if strings.Count(msg, "good: ") != 1 {
		t.Errorf("package name repeated: %q", msg)
	}
	if !strings.Contains(msg, `"contains"`) || !strings.Contains(msg, "int") {
		t.Errorf("message should name the operator and the type: %q", msg)
	}

	// A named string type is text, so it is a pattern.
	type Email string
	eq(t, q().Where("email", "contains", Email("@example.com")).Filter(),
		bson.M{"email": bson.M{"$regex": `@example\.com`, "$options": "i"}})

	// regex is not checked, since a bson.Regex is a pattern too.
	if err := q().Where("name", "regex", bson.Regex{Pattern: "^a"}).Err(); err != nil {
		t.Errorf("regex: unexpected error %v", err)
	}
}

func TestEmptyPatternIsAConditionRatherThanNone(t *testing.T) {
	// Every string contains the empty string, so this matches every document
	// whose field is a string — documented, because a blank search box is how
	// it happens.
	eq(t, q().Where("name", "contains", "").Filter(),
		bson.M{"name": bson.M{"$regex": "", "$options": "i"}})
}

func TestTwoStringConditionsOnOneFieldBothSurvive(t *testing.T) {
	// $regex and $options travel together, so the second cannot share the field
	// document and merge puts it under $and. Dropping one would read as a
	// working query returning the wrong rows.
	built := q().Where("name", "starts with", "a").Where("name", "ends with", "z")
	eq(t, built.Filter(), bson.M{
		"name": bson.M{"$regex": "^a", "$options": "i"},
		"$and": []any{bson.M{"name": bson.M{"$regex": "z$", "$options": "i"}}},
	})
}

func TestQueryStartsWithAnEmptyFilter(t *testing.T) {
	// Documented as "matches every document"; the server's reading of an empty
	// filter is pinned by TestIntegrationEmptyFilterMatchesEveryDocument.
	eq(t, q().Filter(), bson.M{})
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
		// A rejected field must not reach the filter either.
		eq(t, built.Filter(), bson.M{})
	}

	// Same message shape as every other error: the package named once, then the
	// call that went wrong. The field cannot be quoted usefully — it is blank —
	// so the operator is what identifies the call.
	msg := q().Where("", "=", 1).Err().Error()
	if !strings.HasPrefix(msg, "good: ") {
		t.Errorf("message should start with the package name: %q", msg)
	}
	if strings.Count(msg, "good: ") != 1 {
		t.Errorf("package name repeated: %q", msg)
	}
	if !strings.Contains(msg, `"="`) {
		t.Errorf("message should quote the operator: %q", msg)
	}
	if !strings.HasSuffix(msg, good.ErrEmptyField.Error()) {
		t.Errorf("message should end with the sentinel: %q", msg)
	}
}

func TestWhereRejectsAReservedFieldName(t *testing.T) {
	// "$and" is the key merge puts its own conditions under, so a field by that
	// name would build a filter the server rejects. The rest of the "$" names
	// are the query language's too: a stored field spelled that way cannot be
	// matched by naming it.
	for _, field := range []string{"$and", "$or", "$expr", "$"} {
		built := q().Where(field, "=", 1)
		if !errors.Is(built.Err(), good.ErrReservedField) {
			t.Errorf("Where(%q): want ErrReservedField, got %v", field, built.Err())
		}
		eq(t, built.Filter(), bson.M{})
	}

	// A "$" anywhere but the front is an ordinary character, and a dotted path
	// still reaches into a subdocument.
	for _, field := range []string{"a$b", "price.us$", " $and"} {
		if err := q().Where(field, "=", 1).Err(); err != nil {
			t.Errorf("Where(%q): unexpected error %v", field, err)
		}
	}

	msg := q().Where("$and", "=", 1).Err().Error()
	if strings.Count(msg, "good: ") != 1 {
		t.Errorf("package name repeated: %q", msg)
	}
	if !strings.Contains(msg, `"$and"`) {
		t.Errorf("message should quote the offending field: %q", msg)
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

func TestFilterIsTheQueryOwnMap(t *testing.T) {
	// Documented contract: Filter returns the query's own map, not a copy, so
	// writing to it changes what the query will run.
	built := q().Where("age", ">=", 18)
	built.Filter()["status"] = "active"
	eq(t, built.Filter(), bson.M{"age": bson.M{"$gte": 18}, "status": "active"})

	// And the next Where sees the write.
	built.Where("age", "<", 65)
	eq(t, built.Filter(), bson.M{
		"age":    bson.M{"$gte": 18, "$lt": 65},
		"status": "active",
	})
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

func TestSameFieldMergesIntoTheFieldDocWhileAnAndExists(t *testing.T) {
	// The shared-filter plus per-request-filter shape from the README: an $and
	// is already there from an earlier clash, and the newcomer still belongs in
	// the field's own operator document because nothing there conflicts.
	built := q().
		Where("age", ">", 18).
		Where("age", ">", 21).
		Where("age", "<", 65)
	eq(t, built.Filter(), bson.M{
		"age":  bson.M{"$gt": 18, "$lt": 65},
		"$and": []any{bson.M{"age": bson.M{"$gt": 21}}},
	})

	// Another field is unaffected by the $and being present.
	built.Where("status", "=", "active")
	eq(t, built.Filter(), bson.M{
		"age":    bson.M{"$gt": 18, "$lt": 65},
		"status": "active",
		"$and":   []any{bson.M{"age": bson.M{"$gt": 21}}},
	})
}

func TestAnUnrecognisedAndShapeIsKeptAsOneBranch(t *testing.T) {
	// Filter() hands out the query's own map, so a caller can put an $and there
	// in a shape this package never writes. It is kept as a branch rather than
	// dropped: losing it would silently widen the query.
	built := q().Where("age", ">", 18)
	built.Filter()["$and"] = bson.M{"legacy": true} // a document, not []any
	built.Where("age", ">", 21)                     // clashes, so it goes to $and

	eq(t, built.Filter(), bson.M{
		"age": bson.M{"$gt": 18},
		"$and": []any{
			bson.M{"legacy": true},
			bson.M{"age": bson.M{"$gt": 21}},
		},
	})
}

func TestMergingDoesNotWriteIntoTheCallersMap(t *testing.T) {
	// An equality stores the caller's value as it stands, so the document under
	// a field can be a map the caller still holds. Merging must not write into
	// it: the query would be right, and the caller's map would be quietly wrong
	// everywhere else it is used.
	callers := bson.M{"$gt": 5}
	built := q().Where("age", "=", callers).Where("age", "<", 9)

	eq(t, callers, bson.M{"$gt": 5})
	eq(t, built.Filter(), bson.M{"age": bson.M{"$gt": 5, "$lt": 9}})

	// A second query over the same map sees it as it was written, not as the
	// first query left it.
	other := q().Where("age", "=", callers).Where("age", "<", 3)
	eq(t, callers, bson.M{"$gt": 5})
	eq(t, other.Filter(), bson.M{"age": bson.M{"$gt": 5, "$lt": 3}})
}

func TestAnOperatorDocIsNotMergedWithAnEqualityToADocument(t *testing.T) {
	// The mirror of TestEqualityToADocumentIsNotMergedInto: this time the
	// operator document is already there and the newcomer is the exact-match
	// document. It is a value, not an operator document, so it cannot join.
	built := q().
		Where("pref", ">", 1).
		Where("pref", "=", bson.M{"theme": "dark"})
	eq(t, built.Filter(), bson.M{
		"pref": bson.M{"$gt": 1},
		"$and": []any{bson.M{"pref": bson.M{"theme": "dark"}}},
	})
}

func TestEqualityToAnEmptyDocumentIsNotMergedInto(t *testing.T) {
	// {"pref": {}} matches an empty subdocument exactly. It has no keys to
	// conflict with, but it is a value, not an operator document, so merging
	// into it would change what it means.
	built := q().
		Where("pref", "=", bson.M{}).
		Where("pref", ">", 1)
	eq(t, built.Filter(), bson.M{
		"pref": bson.M{},
		"$and": []any{bson.M{"pref": bson.M{"$gt": 1}}},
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
// composition
// ---------------------------------------------------------------------------

func TestDollarOperatorPassesThrough(t *testing.T) {
	// An operator this package has no word for still works.
	eq(t, q().Where("loc", "$near", bson.M{"$geometry": 1}).Filter(),
		bson.M{"loc": bson.M{"$near": bson.M{"$geometry": 1}}})

	// The case is kept: the server's names are camelCase and it rejects
	// "$elemmatch" as unknown, so lowering the name here would break the hatch.
	eq(t, q().Where("scores", "$elemMatch", bson.M{"$gt": 80}).Filter(),
		bson.M{"scores": bson.M{"$elemMatch": bson.M{"$gt": 80}}})

	// Surrounding spaces are forgiven, as they are for a word.
	eq(t, q().Where("loc", " $near ", 1).Filter(), bson.M{"loc": bson.M{"$near": 1}})

	// The sigil says "mine to get right", so a typo in one is not a build error;
	// it reaches the server, which answers "unknown operator: $gtee".
	built := q().Where("age", "$gtee", 1)
	if err := built.Err(); err != nil {
		t.Fatalf("a $-name is not checked: %v", err)
	}
	eq(t, built.Filter(), bson.M{"age": bson.M{"$gtee": 1}})

	// Passed through means passed through: $eq is not collapsed to a bare value
	// the way the "=" operator is.
	eq(t, q().Where("status", "$eq", "active").Filter(),
		bson.M{"status": bson.M{"$eq": "active"}})
}

func TestPassthroughMergesLikeAnyOtherOperatorDocument(t *testing.T) {
	// Which is what makes the two-key operators that must share a field document
	// expressible one Where at a time.
	eq(t, q().Where("loc", "$near", 1).Where("loc", "$maxDistance", 500).Filter(),
		bson.M{"loc": bson.M{"$near": 1, "$maxDistance": 500}})
}

func TestExistsNeedsABool(t *testing.T) {
	// MongoDB reads any other value for truthiness and says nothing, so an
	// unparsed "false" from a query string matches the documents that do have
	// the field — the opposite of what was asked for.
	built := q().Where("email", "exists", "false")
	if !errors.Is(built.Err(), good.ErrBadExists) {
		t.Fatalf("want ErrBadExists, got %v", built.Err())
	}
	eq(t, built.Filter(), bson.M{})

	msg := built.Err().Error()
	if strings.Count(msg, "good: ") != 1 {
		t.Errorf("package name repeated: %q", msg)
	}
	if !strings.Contains(msg, `"exists"`) || !strings.Contains(msg, "string") {
		t.Errorf("message should name the operator and the type: %q", msg)
	}

	// A named bool type is a bool, as a named string type is a pattern.
	type Flag bool
	eq(t, q().Where("email", "exists", Flag(true)).Filter(),
		bson.M{"email": bson.M{"$exists": true}})

	// The truthiness rule is still available, spelled out.
	eq(t, q().Where("email", "$exists", 1).Filter(),
		bson.M{"email": bson.M{"$exists": 1}})
}

func TestRawMergesRatherThanReplaces(t *testing.T) {
	// A hand-written condition on a field the query already has one on shares the
	// operator document, exactly as a second Where would.
	eq(t, q().Where("age", ">=", 18).Raw(bson.M{"age": bson.M{"$lt": 65}}).Filter(),
		bson.M{"age": bson.M{"$gte": 18, "$lt": 65}})

	// And when they cannot share, the newcomer goes to $and rather than over the
	// top of what is there.
	eq(t, q().Where("age", ">=", 18).Raw(bson.M{"age": bson.M{"$gte": 21}}).Filter(),
		bson.M{
			"age":  bson.M{"$gte": 18},
			"$and": []any{bson.M{"age": bson.M{"$gte": 21}}},
		})

	// A top-level operator is a key like any other.
	eq(t, q().Where("status", "=", "active").
		Raw(bson.M{"$nor": []any{bson.M{"role": "admin"}}}).Filter(),
		bson.M{"status": "active", "$nor": []any{bson.M{"role": "admin"}}})

	// An empty filter adds nothing and is not an error.
	eq(t, q().Where("age", ">", 1).Raw(bson.M{}).Filter(), bson.M{"age": bson.M{"$gt": 1}})
	eq(t, q().Raw(nil).Filter(), bson.M{})
}

func TestRawIsUnchecked(t *testing.T) {
	// The names Where refuses are the caller's to write here — that is what makes
	// it the escape hatch rather than a second Where.
	built := q().Raw(bson.M{"$expr": bson.M{"$gt": []any{"$spent", "$budget"}}, "": 1})
	if err := built.Err(); err != nil {
		t.Fatalf("Raw checks nothing: %v", err)
	}
	eq(t, built.Filter(), bson.M{"$expr": bson.M{"$gt": []any{"$spent", "$budget"}}, "": 1})
}

func TestRawMergesKeysInSortedOrder(t *testing.T) {
	// Two keys that both fall to $and land there in the order they are named, not
	// in Go's map order — which differs from run to run, so an unsorted Raw could
	// not be asserted on and no two log lines would agree.
	want := bson.M{
		"a":    1,
		"b":    2,
		"$and": []any{bson.M{"a": 9}, bson.M{"b": 9}},
	}
	for range 20 {
		built := q().
			Where("a", "=", 1).
			Where("b", "=", 2).
			Raw(bson.M{"b": 9, "a": 9})
		eq(t, built.Filter(), want)
	}
}

func TestAnyOfJoinsBranchesAndTheRestWithAnd(t *testing.T) {
	built := q().Where("status", "=", "active").AnyOf(
		bson.M{"role": "admin"},
		bson.M{"role": "owner"},
	)
	eq(t, built.Filter(), bson.M{
		"status": "active",
		"$or":    []any{bson.M{"role": "admin"}, bson.M{"role": "owner"}},
	})
}

// AnyOf twice must mean (A or B) and (C or D). It works because $or cannot be
// merged into itself, so merge puts the second under $and — which is why this
// test names the behaviour: a change to merge must not quietly turn two AnyOfs
// into one.
func TestDoubleAnyOfComposesRatherThanOverwriting(t *testing.T) {
	built := q().
		AnyOf(bson.M{"role": "admin"}, bson.M{"role": "owner"}).
		AnyOf(bson.M{"region": "eu"}, bson.M{"region": "us"})

	eq(t, built.Filter(), bson.M{
		"$or": []any{bson.M{"role": "admin"}, bson.M{"role": "owner"}},
		"$and": []any{bson.M{"$or": []any{
			bson.M{"region": "eu"},
			bson.M{"region": "us"},
		}}},
	})
}

func TestAnyOfNeedsABranchWithAConditionInIt(t *testing.T) {
	// An empty branch list is a server error; an empty branch matches every
	// document. Both are a list built from a request that carried nothing.
	for _, tt := range []struct {
		name string
		or   []bson.M
	}{
		{"no branches at all", nil},
		{"an empty branch", []bson.M{{}}},
		{"an empty branch among real ones", []bson.M{{"role": "admin"}, {}}},
		{"a nil branch", []bson.M{nil}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			built := q().Where("status", "=", "active").AnyOf(tt.or...)
			if !errors.Is(built.Err(), good.ErrEmptyOr) {
				t.Fatalf("want ErrEmptyOr, got %v", built.Err())
			}
			// Nothing was added, so the filter is what it was before the call.
			eq(t, built.Filter(), bson.M{"status": "active"})
		})
	}

	// The message names the branch, as Page names its arguments.
	msg := q().AnyOf(bson.M{"role": "admin"}, bson.M{}).Err().Error()
	if !strings.Contains(msg, "branch 2") {
		t.Errorf("message should name the branch: %q", msg)
	}
}

func TestAnyOfBranchesAreNotChecked(t *testing.T) {
	// A branch is Raw's hatch one branch at a time, so another query's filter is
	// a branch and nothing inside one is refused.
	other := q().Where("age", ">", 18).Filter()
	built := q().AnyOf(other, bson.M{"$expr": 1})
	if err := built.Err(); err != nil {
		t.Fatalf("branches are not checked: %v", err)
	}
	eq(t, built.Filter(), bson.M{"$or": []any{
		bson.M{"age": bson.M{"$gt": 18}},
		bson.M{"$expr": 1},
	}})
}

// ---------------------------------------------------------------------------
// OrWhere and the grouping closures
// ---------------------------------------------------------------------------

func TestOrWhereIsTheAlternativeToEverythingSoFar(t *testing.T) {
	built := q().Where("name", "contains", "bo").OrWhere("email", "contains", "bo")
	eq(t, built.Filter(), bson.M{"$or": []any{
		bson.M{"name": bson.M{"$regex": "bo", "$options": "i"}},
		bson.M{"email": bson.M{"$regex": "bo", "$options": "i"}},
	}})
}

func TestOrWhereGoesThroughWheresOwnChecks(t *testing.T) {
	// The reason to have it at all: a hand-written AnyOf branch gets none of the
	// operator table, the quoting or the field-name refusals.
	for _, tt := range []struct {
		name string
		or   func() *good.Query[User]
		want error
	}{
		{
			"an unknown operator",
			func() *good.Query[User] { return q().Where("a", "=", 1).OrWhere("age", "bogus", 1) },
			good.ErrBadOperator,
		},
		{
			"a blank field",
			func() *good.Query[User] { return q().Where("a", "=", 1).OrWhere("  ", "=", 1) },
			good.ErrEmptyField,
		},
		{
			"a reserved field",
			func() *good.Query[User] { return q().Where("a", "=", 1).OrWhere("$or", "=", 1) },
			good.ErrReservedField,
		},
		{
			"a pattern that is not a string",
			func() *good.Query[User] { return q().Where("a", "=", 1).OrWhere("name", "contains", 3) },
			good.ErrBadPattern,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			built := tt.or()
			if !errors.Is(built.Err(), tt.want) {
				t.Fatalf("want %v, got %v", tt.want, built.Err())
			}
			// A rejected condition must not reach the filter, and must not have
			// restructured it either.
			eq(t, built.Filter(), bson.M{"a": 1})

			// The message names OrWhere, since that is the call to fix.
			msg := built.Err().Error()
			if !strings.Contains(msg, "OrWhere(") {
				t.Errorf("message should name the call: %q", msg)
			}
			if strings.Count(msg, "good: ") != 1 {
				t.Errorf("package name repeated: %q", msg)
			}
		})
	}
}

func TestWhereAfterOrWhereAndsWithTheWholeAlternative(t *testing.T) {
	// Documented contract, and the one place this builder does not read like SQL:
	// there AND binds tighter and this would be a OR (b AND c). Where means "and
	// the rest of the query" in every other line of a chain, and an OrWhere going
	// past earlier does not suspend that.
	built := q().Where("a", "=", 1).OrWhere("b", "=", 2).Where("c", "=", 3)
	eq(t, built.Filter(), bson.M{
		"$or": []any{bson.M{"a": 1}, bson.M{"b": 2}},
		"c":   3,
	})
}

func TestSecondOrWhereNests(t *testing.T) {
	// a OR b OR c, in the shape that says which call put each branch there.
	// Nothing is flattened for looks.
	built := q().Where("a", "=", 1).OrWhere("b", "=", 2).OrWhere("c", "=", 3)
	eq(t, built.Filter(), bson.M{"$or": []any{
		bson.M{"$or": []any{bson.M{"a": 1}, bson.M{"b": 2}}},
		bson.M{"c": 3},
	}})
}

func TestOrWhereNeedsSomethingToBeAnAlternativeTo(t *testing.T) {
	// {"$or": [{}, {...}]} matches every document, so a first condition spelled
	// OrWhere would widen to the whole collection rather than narrow.
	built := q().OrWhere("b", "=", 2)
	if !errors.Is(built.Err(), good.ErrEmptyOr) {
		t.Fatalf("want ErrEmptyOr, got %v", built.Err())
	}
	eq(t, built.Filter(), bson.M{})
}

func TestOrWhereKeepsTheQueryOwnMap(t *testing.T) {
	// Documented contract: Filter is the query's own map. OrWhere moves the
	// conditions into a branch, so it empties and refills that same map rather
	// than putting a new one in its place.
	built := q().Where("a", "=", 1)
	held := built.Filter()
	built.OrWhere("b", "=", 2)

	if !reflect.DeepEqual(held, built.Filter()) {
		t.Fatal("a filter taken before OrWhere is no longer the query's")
	}
	eq(t, held, bson.M{"$or": []any{bson.M{"a": 1}, bson.M{"b": 2}}})
}

func TestWhereGroupIsOneBranchJoinedWithAnd(t *testing.T) {
	built := q().Where("status", "=", "active").
		WhereGroup(func(g *good.Query[User]) {
			g.Where("name", "contains", "bo").OrWhere("email", "contains", "bo")
		})

	eq(t, built.Filter(), bson.M{
		"status": "active",
		"$or": []any{
			bson.M{"name": bson.M{"$regex": "bo", "$options": "i"}},
			bson.M{"email": bson.M{"$regex": "bo", "$options": "i"}},
		},
	})
}

func TestOrWhereGroupIsTheAlternativeToEverythingSoFar(t *testing.T) {
	built := q().Where("owner_id", "=", 7).
		OrWhereGroup(func(g *good.Query[User]) {
			g.Where("role", "=", "admin").Where("team", "=", "x")
		})

	eq(t, built.Filter(), bson.M{"$or": []any{
		bson.M{"owner_id": 7},
		bson.M{"role": "admin", "team": "x"},
	}})
}

func TestGroupsNest(t *testing.T) {
	// active AND (owner OR (admin AND team)). A group's query is a query, so the
	// closure inside the closure needs nothing new.
	built := q().Where("status", "=", "active").
		WhereGroup(func(g *good.Query[User]) {
			g.Where("owner_id", "=", 7).
				OrWhereGroup(func(g2 *good.Query[User]) {
					g2.Where("role", "=", "admin").Where("team", "=", "x")
				})
		})

	eq(t, built.Filter(), bson.M{
		"status": "active",
		"$or": []any{
			bson.M{"owner_id": 7},
			bson.M{"role": "admin", "team": "x"},
		},
	})
}

func TestAGroupIsMergedIntoTheParentRatherThanReplacingAnything(t *testing.T) {
	// The group is folded in key by key, so merge's rule holds across the
	// boundary: a field the parent already has keeps both conditions, and a
	// second $or cannot share the key so it goes under $and.
	t.Run("a field the parent already has", func(t *testing.T) {
		built := q().Where("age", ">", 18).
			WhereGroup(func(g *good.Query[User]) { g.Where("age", ">", 21) })
		eq(t, built.Filter(), bson.M{
			"age":  bson.M{"$gt": 18},
			"$and": []any{bson.M{"age": bson.M{"$gt": 21}}},
		})
	})

	t.Run("a compatible operator on the same field", func(t *testing.T) {
		built := q().Where("age", ">=", 18).
			WhereGroup(func(g *good.Query[User]) { g.Where("age", "<", 65) })
		eq(t, built.Filter(), bson.M{"age": bson.M{"$gte": 18, "$lt": 65}})
	})

	t.Run("an or beside an or", func(t *testing.T) {
		built := q().AnyOf(bson.M{"role": "admin"}, bson.M{"role": "owner"}).
			WhereGroup(func(g *good.Query[User]) {
				g.Where("region", "=", "eu").OrWhere("region", "=", "us")
			})
		eq(t, built.Filter(), bson.M{
			"$or": []any{bson.M{"role": "admin"}, bson.M{"role": "owner"}},
			"$and": []any{bson.M{"$or": []any{
				bson.M{"region": "eu"},
				bson.M{"region": "us"},
			}}},
		})
	})
}

func TestAnErrorInsideAGroupSurfacesOnTheParent(t *testing.T) {
	for _, tt := range []struct {
		name  string
		build func() *good.Query[User]
	}{
		{
			"WhereGroup",
			func() *good.Query[User] {
				return q().Where("status", "=", "active").
					WhereGroup(func(g *good.Query[User]) { g.Where("age", "bogus", 1) })
			},
		},
		{
			"OrWhereGroup",
			func() *good.Query[User] {
				return q().Where("status", "=", "active").
					OrWhereGroup(func(g *good.Query[User]) { g.Where("age", "bogus", 1) })
			},
		},
		{
			"a group inside a group",
			func() *good.Query[User] {
				return q().Where("status", "=", "active").
					WhereGroup(func(g *good.Query[User]) {
						g.WhereGroup(func(g2 *good.Query[User]) { g2.Where("age", "bogus", 1) })
					})
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			built := tt.build()
			if !errors.Is(built.Err(), good.ErrBadOperator) {
				t.Fatalf("want ErrBadOperator, got %v", built.Err())
			}
			// The group contributed nothing, and the terminal reports it too.
			eq(t, built.Filter(), bson.M{"status": "active"})
			if _, err := built.All(context.Background()); !errors.Is(err, good.ErrBadOperator) {
				t.Errorf("All: want ErrBadOperator, got %v", err)
			}

			// It names the call inside the closure, since that is the one to fix,
			// and is still wrapped with the package name once.
			msg := built.Err().Error()
			if !strings.Contains(msg, `Where("age", "bogus")`) {
				t.Errorf("message should name the failing call: %q", msg)
			}
			if strings.Count(msg, "good: ") != 1 {
				t.Errorf("package name repeated: %q", msg)
			}
		})
	}
}

func TestAnEmptyWhereGroupAddsNothing(t *testing.T) {
	// An AND with nothing in it leaves the query as it was: unlike an empty OR
	// branch, it cannot widen anything, so there is nothing to refuse.
	built := q().Where("status", "=", "active").
		WhereGroup(func(g *good.Query[User]) {})

	if err := built.Err(); err != nil {
		t.Fatalf("an empty group is not an error: %v", err)
	}
	eq(t, built.Filter(), bson.M{"status": "active"})

	// And a query left with no filter at all is still refused at a write.
	empty := q().WhereGroup(func(g *good.Query[User]) {})
	if err := empty.Err(); err != nil {
		t.Fatalf("an empty group is not an error: %v", err)
	}
	eq(t, empty.Filter(), bson.M{})
	if _, err := empty.Delete(context.Background()); !errors.Is(err, good.ErrUnfilteredWrite) {
		t.Errorf("want ErrUnfilteredWrite, got %v", err)
	}
}

func TestOrWhereGroupNeedsAConditionOnBothSides(t *testing.T) {
	// Either way round it would build {"$or": [{}, ...]}, which the server
	// answers with the whole collection — the query meant to widen a little
	// widens to everything. A group built from a request that carried nothing is
	// exactly how that happens.
	t.Run("a group that built nothing", func(t *testing.T) {
		built := q().Where("status", "=", "active").
			OrWhereGroup(func(g *good.Query[User]) {})
		if !errors.Is(built.Err(), good.ErrEmptyOr) {
			t.Fatalf("want ErrEmptyOr, got %v", built.Err())
		}
		eq(t, built.Filter(), bson.M{"status": "active"})
	})

	t.Run("a query with nothing to be an alternative to", func(t *testing.T) {
		built := q().OrWhereGroup(func(g *good.Query[User]) { g.Where("role", "=", "admin") })
		if !errors.Is(built.Err(), good.ErrEmptyOr) {
			t.Fatalf("want ErrEmptyOr, got %v", built.Err())
		}
		eq(t, built.Filter(), bson.M{})
	})
}

func TestAGroupBuildsConditionsAndNothingElse(t *testing.T) {
	// A group becomes a filter, so a sort, a projection or a paging call inside
	// the closure has nowhere to go. Ignoring one is the silent drop this package
	// refuses, the same way a write refuses a skip it cannot carry.
	for _, tt := range []struct {
		name  string
		group func(g *good.Query[User])
	}{
		{"a nil closure", nil},
		{"Sort", func(g *good.Query[User]) { g.Where("a", "=", 1).Sort("-age") }},
		{"Select", func(g *good.Query[User]) { g.Where("a", "=", 1).Select("name") }},
		{"Omit", func(g *good.Query[User]) { g.Where("a", "=", 1).Omit("name") }},
		{"Skip", func(g *good.Query[User]) { g.Where("a", "=", 1).Skip(10) }},
		{"Limit", func(g *good.Query[User]) { g.Where("a", "=", 1).Limit(10) }},
		{"Page", func(g *good.Query[User]) { g.Where("a", "=", 1).Page(2, 20) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, call := range []struct {
				name  string
				build func(func(g *good.Query[User])) *good.Query[User]
			}{
				{"WhereGroup", func(fn func(g *good.Query[User])) *good.Query[User] {
					return q().Where("status", "=", "active").WhereGroup(fn)
				}},
				{"OrWhereGroup", func(fn func(g *good.Query[User])) *good.Query[User] {
					return q().Where("status", "=", "active").OrWhereGroup(fn)
				}},
			} {
				built := call.build(tt.group)
				if !errors.Is(built.Err(), good.ErrBadGroup) {
					t.Fatalf("%s: want ErrBadGroup, got %v", call.name, built.Err())
				}
				// Nothing the closure did reached the query, conditions included.
				eq(t, built.Filter(), bson.M{"status": "active"})

				msg := built.Err().Error()
				if !strings.Contains(msg, call.name) {
					t.Errorf("%s: message should name the call: %q", call.name, msg)
				}
				if strings.Count(msg, "good: ") != 1 {
					t.Errorf("%s: package name repeated: %q", call.name, msg)
				}
			}
		})
	}

	// The message names what the group set, so the line to move is findable.
	msg := q().Where("a", "=", 1).
		WhereGroup(func(g *good.Query[User]) { g.Sort("-age") }).
		Err().Error()
	if !strings.Contains(msg, "Sort inside a group") {
		t.Errorf("message should name what the group set: %q", msg)
	}
}

func TestAGroupQueryIsAQueryAndCarriesNoCollection(t *testing.T) {
	// The closure gets a full builder — Raw, AnyOf and ID work in a group as they
	// do outside one — and it has no collection, since building conditions never
	// touches the server.
	built := q().WhereGroup(func(g *good.Query[User]) {
		g.Raw(bson.M{"$expr": 1}).
			AnyOf(bson.M{"role": "admin"}, bson.M{"role": "owner"})

		if _, err := g.All(context.Background()); !errors.Is(err, good.ErrNoCollection) {
			t.Errorf("a group query should have no collection, got %v", err)
		}
	})

	eq(t, built.Filter(), bson.M{
		"$expr": 1,
		"$or":   []any{bson.M{"role": "admin"}, bson.M{"role": "owner"}},
	})
}

func TestGroupsAreMutableLikeAnyOtherStep(t *testing.T) {
	// Documented contract: chaining mutates and returns the same query.
	base := q().Where("a", "=", 1)
	same := base.WhereGroup(func(g *good.Query[User]) { g.Where("b", "=", 2) })
	if base != same {
		t.Fatal("WhereGroup should return the same query")
	}
	if base != base.OrWhereGroup(func(g *good.Query[User]) { g.Where("c", "=", 3) }) {
		t.Fatal("OrWhereGroup should return the same query")
	}
	if base != base.OrWhere("d", "=", 4) {
		t.Fatal("OrWhere should return the same query")
	}
}

func TestAnAndFromRawKeepsEveryBranchWhenSomethingLaterCollides(t *testing.T) {
	// merge writes $and as []any, but Raw lets any shape in, and bson.A is a
	// named type that a case []any would not catch. Read as one opaque branch it
	// would build {"$and": [[...]]}, which the server rejects.
	for _, tt := range []struct {
		name string
		and  any
	}{
		{"bson.A", bson.A{bson.M{"a": 1}}},
		{"[]bson.M", []bson.M{{"a": 1}}},
		{"[]any", []any{bson.M{"a": 1}}},
		{"a value that is not a slice at all", bson.M{"a": 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			built := q().
				Raw(bson.M{"$and": tt.and}).
				Where("age", ">", 18).
				Where("age", ">", 21) // collides, so it needs the $and
			eq(t, built.Filter(), bson.M{
				"age":  bson.M{"$gt": 18},
				"$and": []any{bson.M{"a": 1}, bson.M{"age": bson.M{"$gt": 21}}},
			})
		})
	}
}

func TestAnAndFromRawIsKeptAsWrittenUntilItIsAppendedTo(t *testing.T) {
	// Nothing is rewritten for its own sake: the shape the caller passed is the
	// shape the filter carries until a later condition has to go in beside it.
	given := bson.A{bson.M{"a": 1}}
	eq(t, q().Raw(bson.M{"$and": given}).Filter(), bson.M{"$and": given})
}

func TestAppendingToAndDoesNotWriteIntoTheCallersArray(t *testing.T) {
	// A caller's slice with room to spare is still the caller's: appending into
	// it would put a branch of this query in an array they still hold, and their
	// next append would silently change the filter.
	branches := make([]any, 1, 4)
	branches[0] = bson.M{"a": 1}

	built := q().
		Raw(bson.M{"$and": branches}).
		Where("age", ">", 18).
		Where("age", ">", 21)

	if tail := branches[:cap(branches)][1]; tail != nil {
		t.Errorf("wrote into the caller's array: %#v", tail)
	}
	eq(t, built.Filter(), bson.M{
		"age":  bson.M{"$gt": 18},
		"$and": []any{bson.M{"a": 1}, bson.M{"age": bson.M{"$gt": 21}}},
	})
}

func TestAnAndFromRawIsNestedWhenTheQueryAlreadyHasOne(t *testing.T) {
	// AND inside AND means the same thing, so this is left as it reads rather
	// than flattened — and TestIntegrationNestedAndRuns pins that the server
	// takes it.
	built := q().
		Where("age", ">", 18).
		Where("age", ">", 21).
		Raw(bson.M{"$and": bson.A{bson.M{"a": 1}}})

	eq(t, built.Filter(), bson.M{
		"age": bson.M{"$gt": 18},
		"$and": []any{
			bson.M{"age": bson.M{"$gt": 21}},
			bson.M{"$and": bson.A{bson.M{"a": 1}}},
		},
	})
}

// ---------------------------------------------------------------------------
// id
// ---------------------------------------------------------------------------

const hexID = "507f1f77bcf86cd799439011"

// Key stands for the named string types people use for typed ids. Only a plain
// string is converted, so this passes through.
type Key string

func TestIDConvertsAHexString(t *testing.T) {
	oid, err := bson.ObjectIDFromHex(hexID)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, q().ID(hexID).Filter(), bson.M{"_id": oid})
}

func TestIDUsesAnyOtherTypeAsGiven(t *testing.T) {
	oid, err := bson.ObjectIDFromHex(hexID)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		id   any
		want any
	}{
		{"an int key", 42, 42},
		{"an int64 key", int64(42), int64(42)},
		{"an ObjectID already converted", oid, oid},
		{"a named string type", Key("user-42"), Key("user-42")},
		{"a composite key", bson.M{"tenant": 1, "seq": 7}, bson.M{"tenant": 1, "seq": 7}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			built := q().ID(tt.id)
			if err := built.Err(); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			eq(t, built.Filter(), bson.M{"_id": tt.want})
		})
	}
}

func TestIDRejectsAStringThatIsNotAHexObjectID(t *testing.T) {
	// Nothing here is kept as a literal _id. A string _id is a real thing to
	// have, but it goes through Where, so the shape of the string never decides
	// what the query means.
	tests := []struct {
		name string
		id   string
	}{
		{"a plain string key", "user-42"},
		{"23 characters", hexID[:23]},
		{"25 characters", hexID + "a"},
		{"24 non-hex characters", "zzzzzzzzzzzzzzzzzzzzzzzz"},
		{"empty", ""},
		{"hex with surrounding space", " " + hexID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			built := q().ID(tt.id)
			if !errors.Is(built.Err(), good.ErrBadID) {
				t.Fatalf("ID(%q): want ErrBadID, got %v", tt.id, built.Err())
			}
			// A rejected id must not reach the filter: a query that runs with
			// the wrong _id is worse than one that refuses to run.
			eq(t, built.Filter(), bson.M{})
		})
	}
}

func TestIDAcceptsUppercaseHex(t *testing.T) {
	// The driver decodes either case, and an id is the same id however it was
	// printed.
	oid, err := bson.ObjectIDFromHex(hexID)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, q().ID(strings.ToUpper(hexID)).Filter(), bson.M{"_id": oid})
}

func TestBadIDMessageSaysWhatToDoInstead(t *testing.T) {
	msg := q().ID("user-42").Err().Error()

	if strings.Count(msg, "good: ") != 1 {
		t.Errorf("package name repeated: %q", msg)
	}
	if !strings.Contains(msg, `"user-42"`) {
		t.Errorf("message should quote the offending id: %q", msg)
	}
	if !strings.Contains(msg, good.ErrBadID.Error()) {
		t.Errorf("message should carry the sentinel: %q", msg)
	}
	// The whole point of refusing: the caller has somewhere to go.
	if !strings.Contains(msg, `Where("_id", "=", id)`) {
		t.Errorf("message should name the alternative: %q", msg)
	}
}

func TestBadIDReachesTheTerminalMethods(t *testing.T) {
	if _, err := q().ID("user-42").All(context.Background()); !errors.Is(err, good.ErrBadID) {
		t.Errorf("All: want ErrBadID, got %v", err)
	}
	if _, err := q().ID("user-42").One(context.Background()); !errors.Is(err, good.ErrBadID) {
		t.Errorf("One: want ErrBadID, got %v", err)
	}
}

func TestTwoIDsFallBackToAnd(t *testing.T) {
	// Two equalities on one field cannot share a document, so merge sends the
	// second to $and — a filter that matches nothing, which is what asking for
	// two ids means.
	other := "507f191e810c19729de860ea"
	a, err := bson.ObjectIDFromHex(hexID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := bson.ObjectIDFromHex(other)
	if err != nil {
		t.Fatal(err)
	}

	eq(t, q().ID(hexID).ID(other).Filter(), bson.M{
		"_id":  a,
		"$and": []any{bson.M{"_id": b}},
	})
}

func TestIDComposesWithTheRestOfTheBuilder(t *testing.T) {
	oid, err := bson.ObjectIDFromHex(hexID)
	if err != nil {
		t.Fatal(err)
	}

	built := q().ID(hexID).Where("status", "=", "active").Select("name")
	if err := built.Err(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	eq(t, built.Filter(), bson.M{"_id": oid, "status": "active"})
	eq(t, built.Projection(), bson.D{{Key: "name", Value: 1}})
}

// ---------------------------------------------------------------------------
// projection
// ---------------------------------------------------------------------------

func TestProjectionIsUnsetUntilAskedFor(t *testing.T) {
	// No Select and no Omit means no projection option at all, rather than an
	// empty document — which MongoDB reads as "include nothing but _id".
	if got := q().Projection(); got != nil {
		t.Errorf("want nil, got %#v", got)
	}
}

func TestSelectBuildsAnInclusionProjection(t *testing.T) {
	eq(t, q().Select("name", "email").Projection(),
		bson.D{{Key: "name", Value: 1}, {Key: "email", Value: 1}})
}

func TestOmitBuildsAnExclusionProjection(t *testing.T) {
	eq(t, q().Omit("email", "tags").Projection(),
		bson.D{{Key: "email", Value: 0}, {Key: "tags", Value: 0}})
}

func TestProjectionKeepsTheOrderFieldsWereNamed(t *testing.T) {
	// A bson.D is ordered and the driver marshals it as written, so separate
	// calls have to read the same way one call with the same fields does.
	eq(t, q().Select("b").Select("a").Select("c").Projection(),
		bson.D{{Key: "b", Value: 1}, {Key: "a", Value: 1}, {Key: "c", Value: 1}})
}

func TestNamingAFieldTwiceSetsItOnce(t *testing.T) {
	// Two entries with the same key is a projection document MongoDB rejects,
	// so the second call overwrites the first where it already is.
	eq(t, q().Select("name", "email", "name").Projection(),
		bson.D{{Key: "name", Value: 1}, {Key: "email", Value: 1}})
}

func TestProjectionMixingIsRejectedInBothDirections(t *testing.T) {
	if err := q().Select("name").Omit("email").Err(); !errors.Is(err, good.ErrMixedProjection) {
		t.Errorf("Select then Omit: want ErrMixedProjection, got %v", err)
	}
	if err := q().Omit("email").Select("name").Err(); !errors.Is(err, good.ErrMixedProjection) {
		t.Errorf("Omit then Select: want ErrMixedProjection, got %v", err)
	}

	err := q().Select("name").Omit("email").Err()
	msg := err.Error()
	if strings.Count(msg, "good: ") != 1 {
		t.Errorf("package name should appear once: %q", msg)
	}
	if !strings.Contains(msg, `Omit("email")`) {
		t.Errorf("message should name the call and the field: %q", msg)
	}
}

func TestOmitIDIsTheOneExclusionAllowedAlongsideSelect(t *testing.T) {
	// MongoDB's single exception to the inclusion/exclusion rule.
	got := q().Select("name").Omit("_id")
	if err := got.Err(); err != nil {
		t.Fatalf("Select then Omit(_id): %v", err)
	}
	eq(t, got.Projection(), bson.D{{Key: "name", Value: 1}, {Key: "_id", Value: 0}})

	// And in the other order, since Omit("_id") commits the query to nothing.
	got = q().Omit("_id").Select("name")
	if err := got.Err(); err != nil {
		t.Fatalf("Omit(_id) then Select: %v", err)
	}
	eq(t, got.Projection(), bson.D{{Key: "_id", Value: 0}, {Key: "name", Value: 1}})
}

func TestSelectingIDThenOmittingItLeavesOneEntry(t *testing.T) {
	// The shape a caller writes by listing every field they want and then
	// dropping _id. Two _id keys in one projection is a document the server
	// rejects, so the exclusion has to replace the inclusion.
	eq(t, q().Select("name", "_id").Omit("_id").Projection(),
		bson.D{{Key: "name", Value: 1}, {Key: "_id", Value: 0}})
}

func TestOmitIDAloneDoesNotBlockAFollowingOmit(t *testing.T) {
	got := q().Omit("_id").Omit("email")
	if err := got.Err(); err != nil {
		t.Fatalf("Omit(_id) then Omit: %v", err)
	}
	eq(t, got.Projection(), bson.D{{Key: "_id", Value: 0}, {Key: "email", Value: 0}})
}

func TestProjectionRejectsEmptyAndReservedFieldNames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func() *good.Query[User]
		want  error
	}{
		{"Select blank", func() *good.Query[User] { return q().Select("") }, good.ErrEmptyField},
		{"Select spaces", func() *good.Query[User] { return q().Select("   ") }, good.ErrEmptyField},
		{"Omit blank", func() *good.Query[User] { return q().Omit("") }, good.ErrEmptyField},
		{"Omit spaces", func() *good.Query[User] { return q().Omit("   ") }, good.ErrEmptyField},
		{"Select $", func() *good.Query[User] { return q().Select("$meta") }, good.ErrReservedField},
		{"Omit $", func() *good.Query[User] { return q().Omit("$meta") }, good.ErrReservedField},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.build().Err(); !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}

	// A "$" anywhere but the front is an ordinary character: "tags.$" is the
	// positional operator, and a projection is where it belongs.
	if err := q().Select("tags.$").Err(); err != nil {
		t.Errorf("positional projection: %v", err)
	}
}

func TestARejectedProjectionFieldIsNotAdded(t *testing.T) {
	// The chain keeps going after a build error, so the half-built projection
	// must not carry the field that caused it.
	got := q().Select("name").Select("$meta").Projection()
	eq(t, got, bson.D{{Key: "name", Value: 1}})
}

func TestProjectionErrorReachesTheTerminalMethods(t *testing.T) {
	ctx := context.Background()
	c := offline(t)

	if _, err := c.Query().Select("name").Omit("email").All(ctx); !errors.Is(err, good.ErrMixedProjection) {
		t.Errorf("All: want ErrMixedProjection, got %v", err)
	}
	if _, err := c.Query().Select("name").Omit("email").One(ctx); !errors.Is(err, good.ErrMixedProjection) {
		t.Errorf("One: want ErrMixedProjection, got %v", err)
	}
}

func TestProjectionIsTheQueryOwnSlice(t *testing.T) {
	// Documented: Projection hands back the query's own slice, not a copy.
	q := q().Select("name")
	q.Projection()[0].Value = 0
	eq(t, q.Projection(), bson.D{{Key: "name", Value: 0}})
}

// ---------------------------------------------------------------------------
// ordering and paging
// ---------------------------------------------------------------------------

func TestSortIsUnsetUntilAskedFor(t *testing.T) {
	if got := q().SortDoc(); got != nil {
		t.Errorf("want nil, got %#v", got)
	}
}

func TestSortKeepsTheOrderKeysWereNamed(t *testing.T) {
	// The whole point of a string spec: a key's position is its priority, and a
	// bson.M would hand the driver a different primary key every run.
	eq(t, q().Sort("-createdAt", "+name", "age").SortDoc(), bson.D{
		{Key: "createdAt", Value: -1},
		{Key: "name", Value: 1},
		{Key: "age", Value: 1},
	})
}

func TestSortAcrossCallsAccumulates(t *testing.T) {
	eq(t, q().Sort("-age").Sort("name").SortDoc(), bson.D{
		{Key: "age", Value: -1},
		{Key: "name", Value: 1},
	})
}

func TestNamingASortKeyTwiceSetsItOnce(t *testing.T) {
	// Same reason as the projection: one key, in the position it was first
	// named, so the primary sort does not move under the caller.
	eq(t, q().Sort("a", "b").Sort("-a").SortDoc(), bson.D{
		{Key: "a", Value: -1},
		{Key: "b", Value: 1},
	})
}

func TestSortForgivesSpacesAroundTheSign(t *testing.T) {
	eq(t, q().Sort("  -  name  ", " age ").SortDoc(), bson.D{
		{Key: "name", Value: -1},
		{Key: "age", Value: 1},
	})
}

func TestSortRejectsSpecsWithNoFieldLeft(t *testing.T) {
	// An empty sort document is no sorting at all, which would read as sorting
	// that silently did nothing.
	for _, tc := range []struct {
		name string
		spec string
		want error
	}{
		{"blank", "", good.ErrEmptyField},
		{"spaces", "   ", good.ErrEmptyField},
		{"minus only", "-", good.ErrEmptyField},
		{"plus only", "+", good.ErrEmptyField},
		{"minus and spaces", "-  ", good.ErrEmptyField},
		{"reserved", "$natural", good.ErrReservedField},
		{"reserved descending", "-$natural", good.ErrReservedField},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := q().Sort(tc.spec).Err()
			if !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
			msg := err.Error()
			if strings.Count(msg, "good: ") != 1 {
				t.Errorf("package name should appear once: %q", msg)
			}
			if !strings.HasPrefix(msg, "good: Sort") {
				t.Errorf("message should name the call: %q", msg)
			}
		})
	}

	// A "$" anywhere but the front is an ordinary character, and dotted paths
	// sort by a subdocument field.
	if err := q().Sort("meta.a$b", "-pref.theme").Err(); err != nil {
		t.Errorf("ordinary field names: %v", err)
	}
}

func TestARejectedSortKeyIsNotAdded(t *testing.T) {
	eq(t, q().Sort("name", "$natural").SortDoc(), bson.D{{Key: "name", Value: 1}})
}

func TestSortWithNoSpecsDoesNothing(t *testing.T) {
	got := q().Sort()
	if err := got.Err(); err != nil {
		t.Fatalf("Sort(): %v", err)
	}
	if got.SortDoc() != nil {
		t.Errorf("want nil, got %#v", got.SortDoc())
	}
}

func TestSortIsTheQueryOwnSlice(t *testing.T) {
	// Documented, same as Filter and Projection.
	q := q().Sort("name")
	q.SortDoc()[0].Value = -1
	eq(t, q.SortDoc(), bson.D{{Key: "name", Value: -1}})
}

func TestSkipAndLimitRejectNegatives(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func() *good.Query[User]
	}{
		{"Skip", func() *good.Query[User] { return q().Skip(-1) }},
		{"Limit", func() *good.Query[User] { return q().Limit(-1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.build().Err()
			if !errors.Is(err, good.ErrBadPaging) {
				t.Fatalf("want ErrBadPaging, got %v", err)
			}
			msg := err.Error()
			if strings.Count(msg, "good: ") != 1 {
				t.Errorf("package name should appear once: %q", msg)
			}
			if !strings.Contains(msg, tc.name+"(-1)") {
				t.Errorf("message should name the call and its argument: %q", msg)
			}
		})
	}
}

func TestPageRejectsArgumentsBelowOne(t *testing.T) {
	// sunday-driver validated perPage and let page through, so Page(0, 10) sent
	// the server a skip of -10.
	for _, tc := range []struct {
		name          string
		page, perPage int64
	}{
		{"page zero", 0, 10},
		{"perPage zero", 1, 0},
		{"both negative", -1, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := q().Sort("_id").Page(tc.page, tc.perPage).Err()
			if !errors.Is(err, good.ErrBadPaging) {
				t.Fatalf("want ErrBadPaging, got %v", err)
			}
			if want := fmt.Sprintf("Page(%d, %d)", tc.page, tc.perPage); !strings.Contains(err.Error(), want) {
				t.Errorf("message should name the call and its arguments: %q", err)
			}
		})
	}
}

func TestPageRejectsASkipThatWouldOverflow(t *testing.T) {
	// (page-1)*perPage wraps around in int64, and a wrap that lands on a positive
	// skip passes the negative check in Skip: page 1<<62 of 4 answered with page 1
	// and no error at all. Refused where the number arrived instead.
	for _, tc := range []struct {
		name          string
		page, perPage int64
	}{
		{"wraps to zero", 1<<62 + 1, 4},
		{"wraps to a small positive skip", 1<<62 + 2, 4},
		{"wraps past the negative check", math.MaxInt64/4 + 2, 4},
		{"the largest page that still fits", math.MaxInt64/20 + 2, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := q().Sort("_id").Page(tc.page, tc.perPage).Err()
			if !errors.Is(err, good.ErrBadPaging) {
				t.Fatalf("want ErrBadPaging, got %v", err)
			}
			if want := fmt.Sprintf("Page(%d, %d)", tc.page, tc.perPage); !strings.Contains(err.Error(), want) {
				t.Errorf("message should name the call and its arguments: %q", err)
			}
		})
	}
}

func TestPageTakesTheLargestSkipThatFits(t *testing.T) {
	// The check is on the skip, not on the page number, so a page whose skip does
	// fit is still built — the boundary belongs on the arithmetic.
	page := int64(math.MaxInt64/20 + 1)
	if err := q().Sort("_id").Page(page, 20).Err(); err != nil {
		t.Fatalf("page %d of 20 fits in an int64: %v", page, err)
	}
}

func TestPageNeedsASort(t *testing.T) {
	// MongoDB promises nothing about the order of an unsorted query, so page 2
	// of one is not the second page of anything.
	err := q().Page(2, 20).Err()
	if !errors.Is(err, good.ErrUnsortedPage) {
		t.Fatalf("want ErrUnsortedPage, got %v", err)
	}
	msg := err.Error()
	if strings.Count(msg, "good: ") != 1 {
		t.Errorf("package name should appear once: %q", msg)
	}
	if !strings.Contains(msg, "Page(2, 20)") {
		t.Errorf("message should name the call and its arguments: %q", msg)
	}
}

func TestPageIsSatisfiedBySortInEitherOrder(t *testing.T) {
	if err := q().Sort("_id").Page(2, 20).Err(); err != nil {
		t.Errorf("Sort then Page: %v", err)
	}
	if err := q().Page(2, 20).Sort("_id").Err(); err != nil {
		t.Errorf("Page then Sort: %v", err)
	}
}

func TestSkipAndLimitDoNotNeedASort(t *testing.T) {
	// "Any twenty documents" is a real request; only page numbers need an order.
	if err := q().Skip(10).Limit(20).Err(); err != nil {
		t.Errorf("Skip and Limit without a sort: %v", err)
	}
}

func TestUnsortedPageReachesTheTerminalMethods(t *testing.T) {
	ctx := context.Background()
	c := offline(t)

	if _, err := c.Query().Page(2, 20).All(ctx); !errors.Is(err, good.ErrUnsortedPage) {
		t.Errorf("All: want ErrUnsortedPage, got %v", err)
	}
	if _, err := c.Query().Page(2, 20).One(ctx); !errors.Is(err, good.ErrUnsortedPage) {
		t.Errorf("One: want ErrUnsortedPage, got %v", err)
	}
	if _, err := c.Query().Page(2, 20).Count(ctx); !errors.Is(err, good.ErrUnsortedPage) {
		t.Errorf("Count: want ErrUnsortedPage, got %v", err)
	}
	// Exists ignores the paging and still reports it: the mistake is the Page
	// call, and which terminal follows it does not change that.
	if _, err := c.Query().Page(2, 20).Exists(ctx); !errors.Is(err, good.ErrUnsortedPage) {
		t.Errorf("Exists: want ErrUnsortedPage, got %v", err)
	}
}

func TestBuildErrorOutranksTheUnsortedPage(t *testing.T) {
	// The build error names a call the caller got wrong; the missing sort is a
	// consequence of a chain that already failed.
	err := q().Where("age", "bogus", 1).Page(2, 20).Err()
	if !errors.Is(err, good.ErrBadOperator) {
		t.Fatalf("want ErrBadOperator, got %v", err)
	}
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
	if _, err := q().Count(ctx); !errors.Is(err, good.ErrNoCollection) {
		t.Errorf("Count: want ErrNoCollection, got %v", err)
	}
	if _, err := q().Exists(ctx); !errors.Is(err, good.ErrNoCollection) {
		t.Errorf("Exists: want ErrNoCollection, got %v", err)
	}

	_, err := q().All(ctx)
	msg := err.Error()
	if !strings.HasPrefix(msg, "good: ") {
		t.Errorf("message should name the package: %q", msg)
	}
	if strings.Count(msg, "good: ") != 1 {
		t.Errorf("package name repeated: %q", msg)
	}
	if msg != "good: "+good.ErrNoCollection.Error() {
		t.Errorf("unexpected message shape: %q", msg)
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

func TestCountAndExistsReportZeroWithTheirError(t *testing.T) {
	// A caller reading only the value must not read a failure as an answer:
	// Exists in particular is one bit, and false is the safer of the two.
	ctx := context.Background()

	n, err := q().Where("age", "bogus", 1).Count(ctx)
	if !errors.Is(err, good.ErrBadOperator) || n != 0 {
		t.Errorf("Count: got (%d, %v)", n, err)
	}
	ok, err := q().Where("age", "bogus", 1).Exists(ctx)
	if !errors.Is(err, good.ErrBadOperator) || ok {
		t.Errorf("Exists: got (%t, %v)", ok, err)
	}
}

// offline builds a Collection pointed at a port nothing is listening on. Only
// good for calls the driver settles client-side, before it selects a server;
// the short selection timeout is so that a call which does reach for one fails
// in a second rather than the default thirty.
func offline(t *testing.T) good.Collection[User] {
	t.Helper()
	client, err := mongo.Connect(options.Client().
		ApplyURI("mongodb://127.0.0.1:1").
		SetDirect(true).
		SetServerSelectionTimeout(time.Second))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	return good.Coll[User](client.Database("good_test").Collection(t.Name()))
}

func TestCollectionStartsAQuery(t *testing.T) {
	// Both entry points only build a filter, so neither needs a server.
	c := offline(t)
	eq(t, c.Query().Filter(), bson.M{})
	eq(t, c.Where("age", ">=", 18).Filter(), bson.M{"age": bson.M{"$gte": 18}})

	// Where is Query().Where, so the build error lands the same way.
	if err := c.Where("age", "bogus", 1).Err(); !errors.Is(err, good.ErrBadOperator) {
		t.Errorf("want ErrBadOperator, got %v", err)
	}
}

func TestInsertAllRejectsAnEmptySlice(t *testing.T) {
	// Inserting nothing is the driver's error, passed through unchanged: no new
	// vocabulary to learn, and not quietly reported as success. InsertMany
	// rejects the slice before it looks for a server, so no server is needed to
	// pin the contract.
	c := offline(t)
	for _, tt := range []struct {
		name string
		docs []User
	}{
		{"empty", []User{}},
		{"nil", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res, err := c.InsertAll(context.Background(), tt.docs)
			if !errors.Is(err, mongo.ErrEmptySlice) {
				t.Fatalf("want mongo.ErrEmptySlice, got %v", err)
			}
			if res != nil {
				t.Errorf("want no result on error, got %+v", res)
			}
		})
	}
}

// cursor builds a real *mongo.Cursor over documents, with no server involved.
func cursor(t *testing.T, docs ...any) *mongo.Cursor {
	t.Helper()
	cur, err := mongo.NewCursorFromDocuments(docs, nil, nil)
	if err != nil {
		t.Fatalf("NewCursorFromDocuments: %v", err)
	}
	return cur
}

func TestDecodeDrainsTheCursor(t *testing.T) {
	got, err := good.Decode[User](context.Background(), cursor(t,
		User{Name: "Ada", Age: 36},
		User{Name: "Bob", Age: 17},
	), nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, got, []User{{Name: "Ada", Age: 36}, {Name: "Bob", Age: 17}})
}

func TestDecodeReturnsAnEmptySliceNotNil(t *testing.T) {
	// The documented reason this exists: [] rather than null in a JSON response.
	got, err := good.Decode[User](context.Background(), cursor(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("want an empty non-nil slice, got %#v", got)
	}
}

func TestDecodeReportsADecodeFailure(t *testing.T) {
	// age is an int on User; a string there fails to decode, and the error is
	// returned rather than a partial slice.
	got, err := good.Decode[User](context.Background(), cursor(t,
		bson.M{"name": "Ada", "age": 36},
		bson.M{"name": "Bob", "age": "seventeen"},
	), nil)
	if err == nil {
		t.Fatalf("want a decode error, got %+v", got)
	}
	if got != nil {
		t.Errorf("want no slice on error, got %#v", got)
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

func TestDecodeRejectsANilCursorWithNoError(t *testing.T) {
	// The driver returns a cursor or an error, never neither, so this pairing is
	// a caller mistake. It is reported rather than read back as an empty match,
	// and it must not panic on the deferred Close.
	got, err := good.Decode[User](context.Background(), nil, nil)
	if !errors.Is(err, good.ErrNilCursor) {
		t.Fatalf("want ErrNilCursor, got %v", err)
	}
	if got != nil {
		t.Errorf("want no slice on error, got %#v", got)
	}

	msg := err.Error()
	if strings.Count(msg, "good: ") != 1 {
		t.Errorf("package name should appear once: %q", msg)
	}
	if !strings.Contains(msg, "Decode") {
		t.Errorf("message should name the call: %q", msg)
	}
}

func TestDecodeErrorWinsOverANilCursor(t *testing.T) {
	// Both nil is the caller's mistake; an error with no cursor is the driver's
	// normal failure shape, and that error is what the caller needs to see.
	want := errors.New("find failed")
	_, err := good.Decode[User](context.Background(), nil, want)
	if !errors.Is(err, want) {
		t.Fatalf("want the original error, got %v", err)
	}
	if errors.Is(err, good.ErrNilCursor) {
		t.Errorf("ErrNilCursor should not shadow the real error: %v", err)
	}
}
