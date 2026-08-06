package good

import (
	"context"
	"fmt"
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
// An operator this package does not know is an error, not a fallback to
// equality: a typo must not become a query that quietly matches the wrong
// documents.
//
// The field name is used exactly as given — MongoDB allows spaces and dots in
// field names, and dots reach into subdocuments — with two exceptions. A name
// that is blank or only spaces is [ErrEmptyField], and one beginning with "$"
// is [ErrReservedField]: those belong to the query language, and "$and" is
// where this package puts conditions that cannot share a field document.
func (q *Query[T]) Where(field, op string, value any) *Query[T] {
	if strings.TrimSpace(field) == "" {
		return q.fail(fmt.Errorf("good: Where(op %q): %w", op, ErrEmptyField))
	}
	if strings.HasPrefix(field, "$") {
		return q.fail(fmt.Errorf("good: Where(%q, %q): %w", field, op, ErrReservedField))
	}
	v, err := cond(op, value)
	if err != nil {
		return q.fail(fmt.Errorf("good: Where(%q, %q): %w", field, op, err))
	}
	merge(q.filter, field, v)
	return q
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
// Both arguments must be at least 1, or the query fails with [ErrBadPaging].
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
	if page < 1 || perPage < 1 {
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
func (q *Query[T]) shapes() bool {
	return len(q.sort) > 0 || len(q.proj) > 0 || q.skip > 0 || q.limit > 0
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
