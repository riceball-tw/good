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
	err    error
}

// NewQuery builds a query with no collection attached. Chaining and
// [Query.Filter] work as usual, so a filter can be unit tested without a
// server; terminal methods return [ErrNoCollection].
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
	err := q.coll.FindOne(ctx, q.filter, opts...).Decode(&out)
	return out, err
}
