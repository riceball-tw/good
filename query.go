package good

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Query is a filter plus the handful of find options you set on almost every
// query. It is mutable: each method changes the query and returns it, the same
// way the driver's own options builders work.
//
// Errors made while chaining are recorded and reported by [Query.Err] and by
// every terminal method.
//
// Because it is mutable, a Query belongs to one request rather than being a
// reusable base, and must not be shared across goroutines. A [Collection] holds
// no per-query state and is safe to share.
type Query[T any] struct {
	coll   *mongo.Collection
	filter bson.M
	proj   bson.D
	sort   bson.D
	skip   int64
	limit  int64
	err    error

	// Which kind of projection Select and Omit have built so far, so mixing the
	// two is caught where the mistake is made rather than by the server.
	// Omit("_id") counts as neither.
	includes bool
	excludes bool

	// The error Page leaves behind, reported only if no sort ever arrives. Page
	// can be called before Sort, so the check belongs at the terminal rather
	// than in Page.
	needSort error
}

// NewQuery builds a query with no collection attached. Chaining,
// [Query.Filter] and [Query.Projection] work as usual, so a query can be unit
// tested without a server; terminal methods return [ErrNoCollection].
//
// A write terminal reports what is wrong with the query itself first — an empty
// filter, a skip or a limit it cannot honour — and the missing collection only
// when there is nothing else to say, so a write can be tested here too.
func NewQuery[T any]() *Query[T] {
	return &Query[T]{filter: bson.M{}}
}

// Err reports the first error recorded while building the query, including a
// [Query.Page] that never got a sort.
func (q *Query[T]) Err() error {
	if q.err != nil {
		return q.err
	}
	return q.unsorted()
}

// unsorted reports Page's deferred error while the query still has no sort, so
// that Sort before Page and Sort after Page both satisfy it.
func (q *Query[T]) unsorted() error {
	if q.needSort != nil && len(q.sort) == 0 {
		return q.needSort
	}
	return nil
}

// fail records the first error and keeps the chain going, so the caller need not
// check after every step.
func (q *Query[T]) fail(err error) *Query[T] {
	if q.err == nil {
		q.err = err
	}
	return q
}

// check reports why this query cannot run, if it cannot.
func (q *Query[T]) check() error {
	if err := q.Err(); err != nil {
		return err
	}
	if q.coll == nil {
		return fmt.Errorf("good: %w", ErrNoCollection)
	}
	return nil
}

// ---------------------------------------------------------------------------
// filter
// ---------------------------------------------------------------------------

// Where adds a condition, joined to the rest with AND.
//
//	q.Where("age", ">=", 18).Where("status", "=", "active")
//	// {"age": {"$gte": 18}, "status": "active"}
//
// Operators: =, !=, >, >=, <, <=, in, nin. Case and surrounding spaces are
// forgiven, and gt/gte/lt/lte/ne/eq work as words.
//
// For arrays and for the shape of a field there are all, size, exists, type, mod
// and elemMatch:
//
//	q.Where("tags", "all", []string{"go", "db"})   // has every one of them
//	q.Where("tags", "size", 2)                     // exactly two elements
//	q.Where("email", "exists", false)              // no such field
//	q.Where("scores", "elemMatch", bson.M{"$gt": 80, "$lt": 90})
//
// Their values go to the server as given, since a wrong one is an error the
// server names — except exists, which takes a bool and nothing else
// ([ErrBadExists]). MongoDB reads any other value for truthiness without
// complaint, so an unparsed "false" from a query string would match the
// documents that do have the field.
//
// For text there are contains, starts with, ends with, like and regex:
//
//	q.Where("name", "contains", "bo")      // {"$regex": "bo", "$options": "i"}
//	q.Where("name", "starts with", "Ada")  // anchored with ^
//	q.Where("email", "ends with", ".org")  // anchored with $
//	q.Where("name", "like", "%bo_b%")      // % is any run, _ is any one
//
// The first four quote every regular-expression metacharacter in the value and
// match without regard to case, so a search box can be handed to them as it
// stands: contains(".*") looks for a full stop followed by an asterisk, not for
// everything. They take a string — a named string type counts — and anything
// else is [ErrBadPattern] rather than the fmt.Sprint of itself. An empty pattern
// is not an error and is not "no condition": it matches every document whose
// field is a string, which is a filter, so a blank search box is worth checking
// for before one is built.
//
// Their price is that a quoted pattern cannot use an index the way a prefix can,
// except for starts with, which anchors at the front and therefore can. contains
// on a large collection is a scan; MongoDB's text index or Atlas Search is the
// answer for that, and neither is what this operator is.
//
// regex is the escape hatch and is passed through exactly as given, with no
// flags added, so bson.Regex{Pattern: p, Options: "i"} works and is how flags
// get in. Never hand it a value from outside the program: an unquoted pattern
// means whatever its metacharacters say, so "C++" is a run of Cs rather than a
// language, and a term the server cannot compile is an error from the query
// rather than a search that found nothing.
//
// An operator beginning with "$" is passed through as spelled, which is how one
// this package has no word for still works:
//
//	q.Where("loc", "$near", bson.M{"$geometry": p})
//	q.Where("age", "$not", bson.M{"$gt": 5})   // $not is a field operator
//
// It keeps its case, since the server's names are camelCase and it rejects the
// rest, and nothing about it is checked — "$gtee" is an error from the server
// rather than from the chain. That is the trade the sigil makes: a word is
// checked against the list above, a $-name is the caller's to get right.
//
// A word this package does not know is an error, not a fallback to equality: a
// typo must not become a query that quietly matches the wrong documents.
//
// The field name is used exactly as given — MongoDB allows spaces and dots in
// field names, and dots reach into subdocuments — with two exceptions. A name
// that is blank or only spaces is [ErrEmptyField], and one beginning with "$"
// is [ErrReservedField]: those belong to the query language, and "$and" is
// where this package puts conditions that cannot share a field document.
func (q *Query[T]) Where(field, op string, value any) *Query[T] {
	v, err := whereCond("Where", field, op, value)
	if err != nil {
		return q.fail(err)
	}
	merge(q.filter, field, v)
	return q
}

// whereCond checks a field name and builds the value that goes under it, naming
// the call that was given them. [Query.Where] and [Query.OrWhere] differ only in
// where the result is put, so they must not differ in what they accept.
func whereCond(call, field, op string, value any) (any, error) {
	if strings.TrimSpace(field) == "" {
		return nil, fmt.Errorf("good: %s(op %q): %w", call, op, ErrEmptyField)
	}
	if strings.HasPrefix(field, "$") {
		return nil, fmt.Errorf("good: %s(%q, %q): %w", call, field, op, ErrReservedField)
	}
	v, err := cond(op, value)
	if err != nil {
		return nil, fmt.Errorf("good: %s(%q, %q): %w", call, field, op, err)
	}
	return v, nil
}

// OrWhere adds a condition joined to everything built so far with OR, where
// [Query.Where] would have joined it with AND:
//
//	q.Where("name", "contains", term).OrWhere("email", "contains", term)
//	// {"$or": [
//	//     {"name":  {"$regex": "term", "$options": "i"}},
//	//     {"email": {"$regex": "term", "$options": "i"}},
//	// ]}
//
// The field, the operator and the value take exactly the road they take in
// [Query.Where] — the operator table, the quoted string operators, the refusal
// of a blank or $-prefixed field name — which is what it has over writing the
// same branch by hand for [Query.AnyOf].
//
// It is not [Query.AnyOf] under another name. AnyOf joins its branches to each
// other and the result to the query with AND, so it narrows; OrWhere widens, by
// making everything the query already has one side of the alternative:
//
//	q.Where("a", "=", 1).AnyOf(bson.M{"b": 2}, bson.M{"c": 3})  // a AND (b OR c)
//	q.Where("a", "=", 1).OrWhere("b", "=", 2)                   // a OR b
//
// Everything that comes after is ANDed with the whole of it, so the two together
// read left to right rather than by SQL's precedence:
//
//	q.Where("a", "=", 1).OrWhere("b", "=", 2).Where("c", "=", 3)
//	// (a = 1 OR b = 2) AND c = 3, not a = 1 OR (b = 2 AND c = 3)
//
// SQL binds AND tighter than OR and would read that as the second. This builder
// has no precedence to bind with, and [Query.Where] means "and the rest of the
// query" in every other line of a chain; suspending that rule because an OrWhere
// went past earlier is the kind of thing you would have to remember. Write the
// branch you mean with [Query.WhereGroup], where the parentheses are the closure:
//
//	q.Where("a", "=", 1).OrWhereGroup(func(g *good.Query[User]) {
//		g.Where("b", "=", 2).Where("c", "=", 3)
//	})
//	// a = 1 OR (b = 2 AND c = 3)
//
// Called again it nests — {"$or": [{"$or": [a, b]}, c]} — which is a OR b OR c,
// and is how a second [Query.AnyOf] composes too. Nothing is rewritten to look
// tidier: the shape says which call put each branch there.
//
// A query with no condition in it yet is [ErrEmptyOr]. There is nothing for the
// condition to be an alternative to, and the filter that would say so —
// {"$or": [{}, ...]} — matches every document rather than the one thing asked
// for. Where("a", "=", 1) is what the first condition of a chain is.
func (q *Query[T]) OrWhere(field, op string, value any) *Query[T] {
	v, err := whereCond("OrWhere", field, op, value)
	if err != nil {
		return q.fail(err)
	}
	return q.orInto("OrWhere", bson.M{field: v})
}

// ID matches the document with this _id.
//
//	q.ID("507f1f77bcf86cd799439011") // {"_id": ObjectID("507f1f77bcf86cd799439011")}
//	q.ID(42)                         // {"_id": 42}
//
// A string must be a 24-character hex ObjectID, and is converted to one, so an id
// that arrived from a URL or from JSON needs no conversion at the call site.
// Matching the string itself against a stored ObjectID would find nothing:
// MongoDB compares types before values, so that filter is legal, runs, and
// returns no documents — which reads exactly like an id that does not exist.
//
// Any other type is used as given, so integer, UUID and custom key types keep
// working. That includes a named string type: only a plain string is converted.
//
// A string that is not a hex ObjectID is [ErrBadID], reported by [Query.Err] and
// by every terminal method, rather than a literal match. This package makes no
// guess about the key type — a collection whose _id really is a string wants
// Where("_id", "=", id) — because guessing from the shape of the string is how
// the silent no-match above gets back in.
//
// Called twice, the second id joins the first through $and, like any other
// repeated equality, giving a filter that matches nothing. Two ids is a mistake
// worth seeing rather than one this package picks a winner for.
func (q *Query[T]) ID(id any) *Query[T] {
	v, err := objectID(id)
	if err != nil {
		return q.fail(fmt.Errorf("good: ID(%#v): %w", id, err))
	}
	merge(q.filter, "_id", v)
	return q
}

// Raw joins a hand-written filter with AND. It is the escape hatch for anything
// [Query.Where] does not reach:
//
//	q.Raw(bson.M{"$nor": []any{bson.M{"role": "admin"}}})
//	q.Raw(bson.M{"loc": bson.M{"$nearSphere": p, "$maxDistance": 500}})
//	q.Raw(bson.M{"$expr": bson.M{"$gt": []any{"$spent", "$budget"}}})
//
// Nothing in it is checked. Field names, operator names and values are the
// caller's, which is what makes it the hatch: the blank and $-prefixed names
// Where refuses are yours to write here, $and, $or and $nor included.
//
// Each key is merged the way Where's are, so nothing is replaced. A field this
// query already has a condition on keeps both — they share an operator document
// when they can, and the newcomer goes under $and when they cannot — and an $and
// handed to a query that already has one is nested inside it, which means the
// same thing.
//
// Keys are merged in sorted order, so the filter comes out the same every run.
// Go randomises map iteration, and two keys that both fall to $and would
// otherwise land there in either order, which no test could assert on and no two
// log lines would agree about.
func (q *Query[T]) Raw(filter bson.M) *Query[T] {
	for _, k := range slices.Sorted(maps.Keys(filter)) {
		merge(q.filter, k, filter[k])
	}
	return q
}

// AnyOf matches documents satisfying any one of the given filters, joined to the
// rest of the query with AND:
//
//	q.Where("status", "=", "active").AnyOf(
//		bson.M{"role": "admin"},
//		bson.M{"role": "owner"},
//	)
//	// {"status": "active", "$or": [{"role": "admin"}, {"role": "owner"}]}
//
// Called twice it composes rather than overwriting: the second $or cannot share
// the key, so it goes under $and and the query means (A or B) and (C or D). Both
// are in force, as two Wheres are.
//
// It is what a compound cursor page is made of, where the sort key is not unique
// on its own and _id breaks the tie:
//
//	q.AnyOf(
//		bson.M{"created_at": bson.M{"$lt": lastAt}},
//		bson.M{"created_at": lastAt, "_id": bson.M{"$gt": lastID}},
//	).Sort("-created_at", "_id").Limit(20)
//
// A branch is a filter document and nothing inside it is checked, so it is
// [Query.Raw]'s hatch one branch at a time, and another query's [Query.Filter]
// is a branch.
//
// No branches at all is [ErrEmptyOr], and so is an empty branch among them: both
// are what a list built from a request looks like when the request had nothing in
// it, and neither means what it appears to. The server rejects an empty $or
// outright, while an empty branch matches every document — verified against
// mongo:8, {"$or": [{}]} returns the whole collection — so the query that was
// meant to narrow widens instead, and it still has a filter as far as
// [ErrUnfilteredWrite] can tell.
func (q *Query[T]) AnyOf(filters ...bson.M) *Query[T] {
	if len(filters) == 0 {
		return q.fail(fmt.Errorf("good: AnyOf(): %w", ErrEmptyOr))
	}
	branches := make([]any, len(filters))
	for i, f := range filters {
		if len(f) == 0 {
			return q.fail(fmt.Errorf("good: AnyOf(branch %d): %w", i+1, ErrEmptyOr))
		}
		branches[i] = f
	}
	return q.Raw(bson.M{"$or": branches})
}

// WhereGroup builds one bracketed branch in a closure and joins it to the rest
// of the query with AND. The closure is the pair of brackets:
//
//	q.Where("status", "=", "active").
//		WhereGroup(func(g *good.Query[User]) {
//			g.Where("name", "contains", term).OrWhere("email", "contains", term)
//		})
//	// status = "active" AND (name contains term OR email contains term)
//	// {"status": "active", "$or": [{"name": ...}, {"email": ...}]}
//
// The g handed to the closure is an ordinary [Query] with no collection behind
// it, so every builder in this package works inside a group and works the same
// way there: [Query.Where]'s operator table, the string operators that quote
// their pattern, the blank and $-prefixed field names it refuses, [Query.ID],
// [Query.Raw], [Query.AnyOf], and the merging that keeps two conditions on one
// field. That is the whole of what this has over a hand-written branch of
// [Query.AnyOf], which gets none of them.
//
// Groups nest, since the closure's query is a query:
//
//	q.WhereGroup(func(g *good.Query[User]) {
//		g.Where("owner_id", "=", uid).
//			OrWhereGroup(func(g2 *good.Query[User]) {
//				g2.Where("role", "=", "admin").Where("team", "=", teamID)
//			})
//	})
//	// owner_id = uid OR (role = "admin" AND team = teamID)
//
// What the closure built is folded in key by key, the way [Query.Raw] folds a
// filter, because the keys of a filter are ANDed by the server already and a
// group is ANDed into its parent: the two ANDs are one. A key the parent
// already has is merged rather than replaced — sharing an operator document when
// it can, going under $and when it cannot — so a group can name a field the
// query outside it has already named and both conditions are in force.
//
// A closure that builds no condition adds nothing, as Raw(bson.M{}) does. An
// AND with nothing in it leaves the query exactly as it was, so there is nothing
// to refuse and nothing that could widen the result: a query left with no filter
// at all is still [ErrUnfilteredWrite] at a write terminal. [Query.OrWhereGroup]
// is the one that cannot allow it.
//
// An error made inside the closure is recorded on this query, so it comes out of
// [Query.Err] and out of every terminal method like any other build error, and
// the group contributes nothing. It names the call that was wrong rather than the
// group: a bad operator inside a group is still a Where to fix.
//
// A nil closure is [ErrBadGroup], and so is a group that sets anything but
// conditions — a [Query.Sort], [Query.Select], [Query.Omit], [Query.Skip],
// [Query.Limit] or [Query.Page] inside the closure has nowhere to go once the
// group becomes a filter, and quietly dropping it is what this package exists
// not to do. Set those on the query that runs, outside the closure.
func (q *Query[T]) WhereGroup(fn func(g *Query[T])) *Query[T] {
	g, ok := q.group("WhereGroup", fn)
	if !ok {
		return q
	}
	// Raw is the AND fold, and it does nothing with an empty group.
	return q.Raw(g)
}

// OrWhereGroup builds one bracketed branch in a closure and makes it the
// alternative to everything built so far, where [Query.WhereGroup] would have
// joined it with AND:
//
//	q.Where("owner_id", "=", uid).
//		OrWhereGroup(func(g *good.Query[User]) {
//			g.Where("role", "=", "admin").Where("team", "=", teamID)
//		})
//	// owner_id = uid OR (role = "admin" AND team = teamID)
//	// {"$or": [
//	//     {"owner_id": uid},
//	//     {"role": "admin", "team": teamID},
//	// ]}
//
// It is [Query.OrWhere] with a whole branch in place of the one condition, and
// it follows the same rules: the closure's query is a full [Query] with every
// check and every operator in it, everything the query already had becomes one
// side of the OR, everything after is ANDed with the whole, and a second call
// nests rather than being flattened. [Query.OrWhere] says why, in more words.
//
// It is what a group inside a group is for, since [Query.WhereGroup] AND-joins
// and only this joins with OR:
//
//	q.Where("status", "=", "active").
//		WhereGroup(func(g *good.Query[User]) {
//			g.Where("owner_id", "=", uid).
//				OrWhereGroup(func(g2 *good.Query[User]) {
//					g2.Where("role", "=", "admin").Where("team", "=", teamID)
//				})
//		})
//	// active AND (owner OR (admin AND team))
//
// Two things are [ErrEmptyOr] here that are not in WhereGroup, and they are the
// same mistake from either end: a closure that built no condition, and a query
// that has no condition yet for the group to be an alternative to. Either would
// build an $or with an empty branch in it — {"$or": [{}, {...}]} — which the
// server answers with every document in the collection, so the query meant to
// widen a little widens to everything. A group built from a request that carried
// nothing is exactly how that happens.
//
// Otherwise the refusals are [Query.WhereGroup]'s: a nil closure is
// [ErrBadGroup], so is a sort, a projection or a paging call inside the closure,
// and an error made inside it is recorded on this query and reported by every
// terminal method.
func (q *Query[T]) OrWhereGroup(fn func(g *Query[T])) *Query[T] {
	g, ok := q.group("OrWhereGroup", fn)
	if !ok {
		return q
	}
	return q.orInto("OrWhereGroup", g)
}

// group runs a grouping closure and hands back the filter it built, reporting
// false when the group itself was the mistake — in which case the parent has
// already been failed and must be left alone.
//
// The closure gets a query with no collection, since building conditions never
// touches the server: a group is a filter, and this is the only thing done with
// it.
func (q *Query[T]) group(call string, fn func(g *Query[T])) (bson.M, bool) {
	if fn == nil {
		q.fail(fmt.Errorf("good: %s(nil): %w", call, ErrBadGroup))
		return nil, false
	}

	g := NewQuery[T]()
	fn(g)

	// The group's error travels as it was written, so it names the call inside
	// the closure that went wrong rather than the group, and is wrapped with the
	// package name once. g.err rather than g.Err(): an unsorted Page is reported
	// below, as the Page it is, instead of as a sort the group could not have had.
	if g.err != nil {
		q.fail(g.err)
		return nil, false
	}
	if extra := g.shaping(); extra != "" {
		q.fail(fmt.Errorf("good: %s: %s inside a group: %w", call, extra, ErrBadGroup))
		return nil, false
	}
	return g.filter, true
}

// orInto makes branch the alternative to everything this query has so far,
// shared by [Query.OrWhere] and [Query.OrWhereGroup].
//
// An empty branch, or an empty query to be the alternative to, is [ErrEmptyOr]:
// {"$or": [{}, ...]} matches every document, so neither means what it looks
// like. See [Query.OrWhereGroup].
func (q *Query[T]) orInto(call string, branch bson.M) *Query[T] {
	if len(branch) == 0 {
		return q.fail(fmt.Errorf("good: %s: the group built no condition: %w", call, ErrEmptyOr))
	}
	if len(q.filter) == 0 {
		return q.fail(fmt.Errorf("good: %s: nothing to be an alternative to: %w", call, ErrEmptyOr))
	}

	// The same map, emptied and refilled, rather than a new one: [Query.Filter]
	// is documented as the query's own map, and a caller holding one from before
	// this call still holds the filter this query will run.
	prev := maps.Clone(q.filter)
	clear(q.filter)
	q.filter["$or"] = []any{prev, branch}
	return q
}

// shaping names the first call made on this query that shapes a result rather
// than filtering it, or "" when none was. What [Query.WhereGroup] refuses, and
// what tells findOpts it has options to build.
func (q *Query[T]) shaping() string {
	switch {
	case len(q.sort) > 0:
		return "Sort"
	case len(q.proj) > 0:
		return "Select or Omit"
	case q.skip > 0:
		return "Skip"
	case q.limit > 0:
		return "Limit"
	}
	return ""
}

// Filter returns the filter as built so far. Log it, assert on it in a test, or
// hand it to a driver call this package does not wrap.
//
// It is the query's own map, not a copy: writing to it changes the query.
func (q *Query[T]) Filter() bson.M { return q.filter }

// ---------------------------------------------------------------------------
// projection
// ---------------------------------------------------------------------------

// Select limits the returned fields to the ones named. Everything else is left
// out, except _id, which MongoDB returns unless you Omit it.
//
//	q.Select("name", "email")
//	// projection {"name": 1, "email": 1}
//
// Naming a field twice sets it once: the last call for a field wins, rather
// than writing the name into the projection document a second time.
//
// Mixing Select and Omit is [ErrMixedProjection], reported by [Query.Err] and
// by every terminal method. MongoDB rejects a projection that both includes and
// excludes fields, and it does so at query time, so this refuses it at build
// time instead. Omit("_id") is the one exclusion allowed alongside Select.
//
// Field names are used exactly as given, so dotted paths reach into
// subdocuments, with the same two refusals as [Query.Where]: a name that is
// blank or only spaces is [ErrEmptyField], and one beginning with "$" is
// [ErrReservedField], since the server rejects those as projection keys.
func (q *Query[T]) Select(fields ...string) *Query[T] {
	for _, f := range fields {
		if err := checkField("Select", f); err != nil {
			return q.fail(err)
		}
		if q.excludes {
			return q.fail(fmt.Errorf("good: Select(%q): %w", f, ErrMixedProjection))
		}
		q.includes = true
		q.proj = setKey(q.proj, f, 1)
	}
	return q
}

// Omit drops the named fields from the returned documents, leaving every other
// field in place.
//
//	q.Omit("password_hash", "internal_note")
//	// projection {"password_hash": 0, "internal_note": 0}
//
// Omit("_id") is the one exclusion MongoDB allows alongside [Query.Select], so
// it is the one call that does not commit the query to an exclusion
// projection. Any other mix is [ErrMixedProjection], in either order.
//
// Naming a field twice sets it once, and the same two field names are refused
// as in Select.
func (q *Query[T]) Omit(fields ...string) *Query[T] {
	for _, f := range fields {
		if err := checkField("Omit", f); err != nil {
			return q.fail(err)
		}
		if f != "_id" {
			if q.includes {
				return q.fail(fmt.Errorf("good: Omit(%q): %w", f, ErrMixedProjection))
			}
			q.excludes = true
		}
		q.proj = setKey(q.proj, f, 0)
	}
	return q
}

// Projection returns the projection as built so far, in the order the fields
// were named, or nil if neither [Query.Select] nor [Query.Omit] was called.
// Log it, assert on it in a test, or hand it to a driver call this package does
// not wrap.
//
// It is the query's own slice, not a copy.
func (q *Query[T]) Projection() bson.D { return q.proj }

// checkField rejects the two field names no document path can carry, naming the
// call that was given one. Shared by the projection builders and by [Update],
// which refuse the same two names [Query.Where] does.
func checkField(call, field string) error {
	if strings.TrimSpace(field) == "" {
		return fmt.Errorf("good: %s: %w", call, ErrEmptyField)
	}
	if strings.HasPrefix(field, "$") {
		return fmt.Errorf("good: %s(%q): %w", call, field, ErrReservedField)
	}
	return nil
}

// ---------------------------------------------------------------------------
// ordering and paging
// ---------------------------------------------------------------------------

// Sort sets the sort keys in the compact form mongosh uses: a leading "-" is
// descending, "+" or no sign ascending. The first key is the primary sort.
//
//	q.Sort("-created_at", "_id")
//	// sort {"created_at": -1, "_id": 1}
//
// The order the keys are named is the order they are sorted by, which is why the
// spec is a list of strings and the sort document is a bson.D. Handing the
// driver a bson.M instead — options.Find().SetSort(bson.M{...}) — compiles and
// runs, and picks a different primary key from one execution to the next,
// because Go randomises map iteration.
//
// Naming a field twice sets it once, in the position it was first named, so
// Sort("a", "b").Sort("-a") sorts by a descending then b ascending.
//
// A spec with no field name left in it — "", "-", "+" — is [ErrEmptyField]: an
// empty sort document means no sorting at all, and silently doing nothing is
// worse than an error. A name beginning with "$" is [ErrReservedField], which
// rules out $natural; pass that as a driver option instead, which wins anyway:
//
//	q.All(ctx, options.Find().SetSort(bson.D{{Key: "$natural", Value: 1}}))
func (q *Query[T]) Sort(specs ...string) *Query[T] {
	for _, spec := range specs {
		field, dir, err := sortKey(spec)
		if err != nil {
			return q.fail(err)
		}
		q.sort = setKey(q.sort, field, dir)
	}
	return q
}

// SortDoc returns the sort as built so far, in the order the keys were named, or
// nil if [Query.Sort] was never called. Log it, assert on it in a test, or hand
// it to a driver call this package does not wrap.
//
// It is the query's own slice, not a copy.
func (q *Query[T]) SortDoc() bson.D { return q.sort }

// Skip discards the first n matching documents. A negative n is [ErrBadPaging];
// zero is the same as not calling Skip at all.
//
// Skipping makes the server scan from the start of the result set and throw the
// skipped documents away, so a large skip is slow however good the index is. For
// paging deep into a collection, sort by a unique key and filter on it instead:
//
//	q.Where("_id", ">", lastID).Sort("_id").Limit(20)
func (q *Query[T]) Skip(n int64) *Query[T] {
	if n < 0 {
		return q.fail(fmt.Errorf("good: Skip(%d): %w", n, ErrBadPaging))
	}
	q.skip = n
	return q
}

// Limit caps the number of documents returned. A negative n is [ErrBadPaging];
// zero is the same as not calling Limit at all, which returns every match.
//
// The driver reads a negative limit as "take that many, then close the cursor".
// This refuses it, since a negative limit is far more often a bug than that
// request; pass it as a driver option if you mean it:
//
//	q.All(ctx, options.Find().SetLimit(-1))
//
// Limit has no effect on [Query.One], which asks the server for one document
// already: the driver's FindOne takes a sort and a skip but no limit.
func (q *Query[T]) Limit(n int64) *Query[T] {
	if n < 0 {
		return q.fail(fmt.Errorf("good: Limit(%d): %w", n, ErrBadPaging))
	}
	q.limit = n
	return q
}

// Page sets skip and limit from a 1-based page number, so page 2 of 20 per page
// skips 20 and returns 20.
//
//	q.Sort("-created_at", "_id").Page(2, 20)
//
// Both arguments must be at least 1, or the query fails with [ErrBadPaging]. So
// is a page whose skip does not fit in an int64: (page-1)*perPage would wrap
// around to a small skip and answer with page 1 of the same query, which is the
// silent wrong answer the page-0 refusal is there to avoid.
//
// The query must also have a sort, or it fails with [ErrUnsortedPage]. MongoDB
// promises nothing about the order of an unsorted query, so unsorted page 2 is
// not "the second page" of anything — it can repeat or skip documents the next
// request returns. [Query.Sort] may come before or after Page; the check runs at
// the terminal.
//
// Sort on something unique — _id is the easy choice, as a tiebreaker after the
// key you actually care about. Paging a sort whose keys have duplicate values
// leaves the documents inside a run of ties in no fixed order, so a document can
// appear on two pages, or on none, while the collection is being written to.
func (q *Query[T]) Page(page, perPage int64) *Query[T] {
	if page < 1 || perPage < 1 || page-1 > math.MaxInt64/perPage {
		return q.fail(fmt.Errorf("good: Page(%d, %d): %w", page, perPage, ErrBadPaging))
	}
	if q.needSort == nil {
		q.needSort = fmt.Errorf("good: Page(%d, %d): %w", page, perPage, ErrUnsortedPage)
	}
	return q.Skip((page - 1) * perPage).Limit(perPage)
}

// ---------------------------------------------------------------------------
// reading
// ---------------------------------------------------------------------------

// All runs the query and decodes every match. Extra driver options are applied
// after this query's own, so they win on conflict.
//
// The result is never nil, so an empty match encodes as [] rather than null.
func (q *Query[T]) All(ctx context.Context, opts ...options.Lister[options.FindOptions]) ([]T, error) {
	if err := q.check(); err != nil {
		return nil, err
	}
	if mine := q.findOpts(); mine != nil {
		opts = prepend(mine, opts)
	}
	cur, err := q.coll.Find(ctx, q.filter, opts...)
	return Decode[T](ctx, cur, err)
}

// One returns the first match, honouring the sort, the skip and the projection —
// so Sort("age").Skip(1).One(ctx) is "the second youngest". [Query.Limit] has no
// effect here: the driver's FindOne has no limit to set.
//
// It returns mongo.ErrNoDocuments — the driver's own sentinel — when nothing
// matched:
//
//	u, err := users.Where("email", "=", email).One(ctx)
//	if errors.Is(err, mongo.ErrNoDocuments) { ... }
func (q *Query[T]) One(ctx context.Context, opts ...options.Lister[options.FindOneOptions]) (T, error) {
	var out T
	if err := q.check(); err != nil {
		return out, err
	}
	if mine := q.findOneOpts(); mine != nil {
		opts = prepend(mine, opts)
	}
	err := q.coll.FindOne(ctx, q.filter, opts...).Decode(&out)
	return out, err
}

// findOpts returns this query's own find options, or nil when it has none to
// set — a query that shapes nothing sends the driver no options at all.
func (q *Query[T]) findOpts() *options.FindOptionsBuilder {
	if !q.shapes() {
		return nil
	}
	o := options.Find()
	if len(q.sort) > 0 {
		o.SetSort(q.sort)
	}
	if len(q.proj) > 0 {
		o.SetProjection(q.proj)
	}
	if q.skip > 0 {
		o.SetSkip(q.skip)
	}
	if q.limit > 0 {
		o.SetLimit(q.limit)
	}
	return o
}

// findOneOpts is findOpts for One, which takes no limit.
func (q *Query[T]) findOneOpts() *options.FindOneOptionsBuilder {
	if !q.shapes() {
		return nil
	}
	o := options.FindOne()
	if len(q.sort) > 0 {
		o.SetSort(q.sort)
	}
	if len(q.proj) > 0 {
		o.SetProjection(q.proj)
	}
	if q.skip > 0 {
		o.SetSkip(q.skip)
	}
	return o
}

// shapes reports whether anything was set that shapes the result.
func (q *Query[T]) shapes() bool { return q.shaping() != "" }

// ---------------------------------------------------------------------------
// counting
// ---------------------------------------------------------------------------

// Count counts the matching documents, honouring [Query.Skip] and [Query.Limit]
// so a count and the page it belongs to agree:
//
//	n, err := users.Where("status", "=", "active").Count(ctx)
//
// The total number of matches is therefore the count of a query with no paging
// on it. Count before [Query.Page], or set both back to zero, which is the same
// as never having called them:
//
//	total, err := q.Skip(0).Limit(0).Count(ctx)
//
// The sort is ignored, since the count command takes none and order cannot change
// how many there are, and so is the projection, since what comes back is a number
// rather than documents.
//
// This is the accurate count, including for an empty filter: the driver runs it
// as an aggregation, so the server visits every match. The cheap approximation is
// a different question and a different call — coll.EstimatedDocumentCount(ctx) on
// the embedded collection, which reads collection metadata and takes no filter at
// all.
func (q *Query[T]) Count(
	ctx context.Context,
	opts ...options.Lister[options.CountOptions],
) (int64, error) {
	if err := q.check(); err != nil {
		return 0, err
	}
	if mine := q.countOpts(); mine != nil {
		opts = prepend(mine, opts)
	}
	return q.coll.CountDocuments(ctx, q.filter, opts...)
}

// countOpts returns this query's own count options, or nil when it has none to
// set, as findOpts does for All.
func (q *Query[T]) countOpts() *options.CountOptionsBuilder {
	if q.skip == 0 && q.limit == 0 {
		return nil
	}
	o := options.Count()
	if q.skip > 0 {
		o.SetSkip(q.skip)
	}
	if q.limit > 0 {
		o.SetLimit(q.limit)
	}
	return o
}

// Exists reports whether anything matches at all. It asks for one document and
// only its _id, so the server stops at the first hit:
//
//	taken, err := users.Where("email", "=", email).Exists(ctx)
//
// Counting instead — CountDocuments and then n > 0 — makes the server visit every
// match to answer one bit.
//
// Unlike [Query.Count] it ignores the skip as well as the limit, so it answers
// the same question on a paged query as on the query it was paged from. A bool
// has nowhere to put "on this page": an Exists that honoured the skip would
// answer false for page 5 of something with 50 matches, which reads as "no such
// thing" in the guard clause it was written for. Ask a number for that instead —
// Page(5, 20).Count(ctx) > 0. The sort is ignored too, and the query's own
// projection: only _id comes back either way.
//
// mongo.ErrNoDocuments is the one error that becomes (false, nil). Every other
// error is returned as it is, so a server that could not be reached is never
// reported as "nothing matched".
//
// Driver options are applied after this method's own, so they win — which is how
// a hint or a collation gets in, and also how a caller who does want the skip
// puts it back with options.FindOne().SetSkip(n).
func (q *Query[T]) Exists(
	ctx context.Context,
	opts ...options.Lister[options.FindOneOptions],
) (bool, error) {
	if err := q.check(); err != nil {
		return false, err
	}
	mine := options.FindOne().SetProjection(bson.D{{Key: "_id", Value: 1}})
	err := q.coll.FindOne(ctx, q.filter, prepend(mine, opts)...).Err()
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, mongo.ErrNoDocuments):
		return false, nil
	default:
		return false, err
	}
}

// ---------------------------------------------------------------------------
// writing
// ---------------------------------------------------------------------------

// What a write terminal does with the query's sort. The server takes one on
// updateOne and on findAndModify, and nowhere else.
type sortRule int

const (
	sortSent    sortRule = iota // passed to the server, which orders by it
	sortMoot                    // every match is written, so order means nothing
	sortRefused                 // one document is written and the server takes no sort
)

// checkWrite reports why this query cannot be used for a write, and unwraps the
// update it was given — nil for the terminals that take none.
//
// Beyond the build errors every terminal reports, it refuses the read options
// that a write command has nowhere to put. Ignoring those quietly is how a
// request to change ten documents changes a million, or how a sorted DeleteOne
// removes a document nobody chose.
//
// Everything the caller can fix in the chain is reported before the missing
// collection, which is last: a query from [NewQuery] is then enough to test a
// write path, exactly as it is for a read.
func (q *Query[T]) checkWrite(call string, sort sortRule, update any) (any, error) {
	if err := q.Err(); err != nil {
		return nil, err
	}
	if len(q.filter) == 0 {
		return nil, fmt.Errorf("good: %s: %w", call, ErrUnfilteredWrite)
	}
	if q.skip > 0 || q.limit > 0 {
		return nil, fmt.Errorf("good: %s: %w", call, ErrPagedWrite)
	}
	if sort == sortRefused && len(q.sort) > 0 {
		return nil, fmt.Errorf("good: %s: %w", call, ErrSortedDelete)
	}
	doc, err := updateDoc(call, update)
	if err != nil {
		return nil, err
	}
	if q.coll == nil {
		return nil, fmt.Errorf("good: %w", ErrNoCollection)
	}
	return doc, nil
}

// Update applies an update to every match, and reports how many documents it
// matched and how many it changed.
//
//	res, err := users.Where("status", "=", "trial").
//		Update(ctx, good.Set(bson.M{"status": "expired"}))
//
// The update goes to the driver as given, so it can be an [Update], a bson.M
// such as bson.M{"$set": bson.M{...}}, or an aggregation pipeline.
//
// MatchedCount is the count that says whether anything was found: an update
// setting a field to the value it already holds matches a document and modifies
// none, so a ModifiedCount of zero does not mean "nothing matched".
//
// The query's sort is ignored, because order means nothing when every match is
// written — the driver's UpdateManyOptions has no sort to set. A [Query.Skip],
// [Query.Limit] or [Query.Page] is [ErrPagedWrite] rather than ignored, and an
// empty filter is [ErrUnfilteredWrite]. A projection has no effect either way,
// since what comes back is counts rather than documents.
func (q *Query[T]) Update(
	ctx context.Context,
	update any,
	opts ...options.Lister[options.UpdateManyOptions],
) (*mongo.UpdateResult, error) {
	doc, err := q.checkWrite("Update", sortMoot, update)
	if err != nil {
		return nil, err
	}
	return q.coll.UpdateMany(ctx, q.filter, doc, opts...)
}

// UpdateOne applies an update to one match, the first in the query's sort.
//
//	res, err := users.ID(id).UpdateOne(ctx, good.Set(bson.M{"name": "Ada"}))
//
// The sort is sent to the server, which honours it from MongoDB 8.0 on. Which
// document an unsorted UpdateOne picks is up to the server, so sort when it
// matters.
//
// The same refusals as [Query.Update]: [ErrPagedWrite] for a skip or a limit,
// [ErrUnfilteredWrite] for an empty filter.
func (q *Query[T]) UpdateOne(
	ctx context.Context,
	update any,
	opts ...options.Lister[options.UpdateOneOptions],
) (*mongo.UpdateResult, error) {
	return q.updateOne(ctx, "UpdateOne", update, opts)
}

// Upsert applies an update to one match, or inserts when nothing matches. It is
// [Query.UpdateOne] with the driver's upsert option set, and res.UpsertedID says
// which of the two happened.
//
//	res, err := counters.Where("day", "=", today).
//		Upsert(ctx, good.Inc("hits", 1).SetOnInsert(bson.M{"day": today}))
//
// The inserted document is built from the update and from the filter's equality
// conditions only — a range condition contributes nothing, so
// Where("age", ">", 18).Upsert(...) can insert a document with no age at all,
// one the filter that created it does not match. [Update.SetOnInsert] is how a
// field gets a value on the insert without being overwritten on every update.
func (q *Query[T]) Upsert(
	ctx context.Context,
	update any,
	opts ...options.Lister[options.UpdateOneOptions],
) (*mongo.UpdateResult, error) {
	return q.updateOne(ctx, "Upsert", update,
		prepend(options.UpdateOne().SetUpsert(true), opts))
}

// updateOne is the body UpdateOne and Upsert share, so each names itself in its
// errors.
func (q *Query[T]) updateOne(
	ctx context.Context,
	call string,
	update any,
	opts []options.Lister[options.UpdateOneOptions],
) (*mongo.UpdateResult, error) {
	doc, err := q.checkWrite(call, sortSent, update)
	if err != nil {
		return nil, err
	}
	o := options.UpdateOne()
	if len(q.sort) > 0 {
		o.SetSort(q.sort)
	}
	return q.coll.UpdateOne(ctx, q.filter, doc, prepend(o, opts)...)
}

// Replace overwrites one match with doc, the first in the query's sort.
//
// Every field the new document does not carry is lost — that is what replacement
// means, and with a typed T it means the zero value of every field left unset is
// written. [Query.UpdateOne] with [Set] is what a partial change wants; this is
// for the read-modify-write of a whole document.
//
// The same refusals as [Query.Update]: [ErrPagedWrite] for a skip or a limit,
// [ErrUnfilteredWrite] for an empty filter.
func (q *Query[T]) Replace(
	ctx context.Context,
	doc T,
	opts ...options.Lister[options.ReplaceOptions],
) (*mongo.UpdateResult, error) {
	if _, err := q.checkWrite("Replace", sortSent, nil); err != nil {
		return nil, err
	}
	o := options.Replace()
	if len(q.sort) > 0 {
		o.SetSort(q.sort)
	}
	return q.coll.ReplaceOne(ctx, q.filter, doc, prepend(o, opts)...)
}

// Delete removes every match and reports how many.
//
//	res, err := sessions.Where("expires_at", "<", now).Delete(ctx)
//
// The query's sort is ignored, as in [Query.Update]: order means nothing when
// every match is removed. A [Query.Skip], [Query.Limit] or [Query.Page] is
// [ErrPagedWrite] — the delete command takes no limit, so a limit that was
// quietly dropped here would remove every match instead of the few asked for.
//
// An empty filter is [ErrUnfilteredWrite]. Emptying a collection is a real
// request, but not one worth being one forgotten Where away: ask the embedded
// driver collection, with coll.DeleteMany(ctx, bson.M{}).
func (q *Query[T]) Delete(
	ctx context.Context,
	opts ...options.Lister[options.DeleteManyOptions],
) (*mongo.DeleteResult, error) {
	if _, err := q.checkWrite("Delete", sortMoot, nil); err != nil {
		return nil, err
	}
	return q.coll.DeleteMany(ctx, q.filter, opts...)
}

// DeleteOne removes one match, whichever the server picks.
//
// A sorted query is [ErrSortedDelete] rather than a sort that goes nowhere: the
// driver's DeleteOneOptions has no sort field, because the delete command takes
// none, so Sort("-created_at").DeleteOne(ctx) would remove an arbitrary document
// while reading as though it removed the newest. Deleting the first document in
// an order is what coll.FindOneAndDelete is for.
//
// The same refusals as [Query.Delete] otherwise: [ErrPagedWrite] for a skip or a
// limit, [ErrUnfilteredWrite] for an empty filter.
func (q *Query[T]) DeleteOne(
	ctx context.Context,
	opts ...options.Lister[options.DeleteOneOptions],
) (*mongo.DeleteResult, error) {
	if _, err := q.checkWrite("DeleteOne", sortRefused, nil); err != nil {
		return nil, err
	}
	return q.coll.DeleteOne(ctx, q.filter, opts...)
}

// prepend puts this query's own options before the caller's, so a caller
// setting the same thing overrides it: the driver applies a list of option
// setters in order, and the last write wins.
//
// The caller's slice is left alone.
func prepend[O any](mine options.Lister[O], theirs []options.Lister[O]) []options.Lister[O] {
	out := make([]options.Lister[O], 0, len(theirs)+1)
	out = append(out, mine)
	return append(out, theirs...)
}
