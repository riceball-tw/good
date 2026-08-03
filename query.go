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
	err    error

	// Which kind of projection Select and Omit have built so far, so mixing the
	// two is caught where the mistake is made rather than by the server.
	// Omit("_id") counts as neither.
	includes bool
	excludes bool
}

// NewQuery builds a query with no collection attached. Chaining,
// [Query.Filter] and [Query.Projection] work as usual, so a query can be unit
// tested without a server; terminal methods return [ErrNoCollection].
func NewQuery[T any]() *Query[T] {
	return &Query[T]{filter: bson.M{}}
}

// Err reports the first error recorded while building the query.
func (q *Query[T]) Err() error { return q.err }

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
	if q.err != nil {
		return q.err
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
		if err := checkProjField("Select", f); err != nil {
			return q.fail(err)
		}
		if q.excludes {
			return q.fail(fmt.Errorf("good: Select(%q): %w", f, ErrMixedProjection))
		}
		q.includes = true
		q.proj = setProj(q.proj, f, 1)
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
		if err := checkProjField("Omit", f); err != nil {
			return q.fail(err)
		}
		if f != "_id" {
			if q.includes {
				return q.fail(fmt.Errorf("good: Omit(%q): %w", f, ErrMixedProjection))
			}
			q.excludes = true
		}
		q.proj = setProj(q.proj, f, 0)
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

// checkProjField rejects the two field names a projection cannot carry, naming
// the call that was given one.
func checkProjField(call, field string) error {
	if strings.TrimSpace(field) == "" {
		return fmt.Errorf("good: %s: %w", call, ErrEmptyField)
	}
	if strings.HasPrefix(field, "$") {
		return fmt.Errorf("good: %s(%q): %w", call, field, ErrReservedField)
	}
	return nil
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
	if len(q.proj) > 0 {
		opts = prepend(options.Find().SetProjection(q.proj), opts)
	}
	cur, err := q.coll.Find(ctx, q.filter, opts...)
	return Decode[T](ctx, cur, err)
}

// One returns the first match. It returns mongo.ErrNoDocuments — the driver's
// own sentinel — when nothing matched:
//
//	u, err := users.Where("email", "=", email).One(ctx)
//	if errors.Is(err, mongo.ErrNoDocuments) { ... }
func (q *Query[T]) One(ctx context.Context, opts ...options.Lister[options.FindOneOptions]) (T, error) {
	var out T
	if err := q.check(); err != nil {
		return out, err
	}
	if len(q.proj) > 0 {
		opts = prepend(options.FindOne().SetProjection(q.proj), opts)
	}
	err := q.coll.FindOne(ctx, q.filter, opts...).Decode(&out)
	return out, err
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
