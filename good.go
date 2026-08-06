// Package good is a fluent query builder over the official MongoDB Go driver v2.
//
// It is not an ORM and not a wrapper. A [Collection] embeds *mongo.Collection,
// so every native method is still there; a query compiles to an ordinary bson.M
// you can read with [Query.Filter]; and every terminal method forwards driver
// options, so anything this package does not wrap is one argument away.
//
// What it removes is the chore: cursor decoding, options structs for the things
// you set on every query, and nested bson.M for operators.
//
//	users := good.Coll[User](db.Collection("users"))
//
//	adults, err := users.
//		Where("age", ">=", 18).
//		Where("status", "=", "active").
//		All(ctx) // []User
//
// Rules of the road:
//
//   - A [Query] is mutable, like the driver's own options builders. Chaining
//     mutates and returns the same query, so one belongs to one request and is
//     not safe to share across goroutines. A [Collection] is.
//   - Errors made while building are recorded and returned by the terminal
//     method, and by [Query.Err], so the chain stays flat.
//   - Nothing is added to your filter behind your back: no soft deletes, no
//     default scopes, no automatic timestamps, and no operator guessed from a
//     typo.
//   - A write says no rather than ignoring you. An option no write command can
//     carry — a skip, a limit, a sort on a delete — is an error rather than a
//     silent drop, and an empty filter is an error rather than the whole
//     collection.
package good

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Collection pairs a driver collection with the type its documents decode into.
//
// The driver collection is embedded, so c.InsertOne, c.Indexes, c.Watch, c.Find
// and everything else still work exactly as before. The methods added here are
// the ones that need to know about T.
type Collection[T any] struct {
	*mongo.Collection
}

// Coll wraps a driver collection.
//
//	users := good.Coll[User](db.Collection("users"))
func Coll[T any](c *mongo.Collection) Collection[T] {
	return Collection[T]{Collection: c}
}

// Query starts a query with an empty filter, which matches every document.
func (c Collection[T]) Query() *Query[T] {
	return &Query[T]{coll: c.Collection, filter: bson.M{}}
}

// Where starts a query with one condition. See [Query.Where] for the operators.
func (c Collection[T]) Where(field, op string, value any) *Query[T] {
	return c.Query().Where(field, op, value)
}

// InsertAll inserts a typed slice. The driver's InsertMany takes []any, which
// means copying the slice at every call site; this does it once, here.
//
// An empty or nil slice is the driver's error to give, not this package's:
// InsertMany rejects it with [mongo.ErrEmptySlice], and that is what comes
// back. Inserting nothing is not quietly reported as success.
func (c Collection[T]) InsertAll(
	ctx context.Context,
	docs []T,
	opts ...options.Lister[options.InsertManyOptions],
) (*mongo.InsertManyResult, error) {
	anys := make([]any, len(docs))
	for i := range docs {
		anys[i] = docs[i]
	}
	return c.Collection.InsertMany(ctx, anys, opts...)
}

// Decode drains a cursor into a slice and closes it. It also takes the error
// from the call that produced the cursor, so no error check is needed in
// between:
//
//	cur, err := coll.Find(ctx, filter)
//	users, err := good.Decode[User](ctx, cur, err)
//
// The result is never nil, so an empty match encodes as [] rather than null.
//
// A nil cursor with no error is [ErrNilCursor]: the driver returns a cursor or
// an error, never neither, so that pairing is a caller mistake and reporting it
// beats reading back as an empty result.
func Decode[T any](ctx context.Context, cur *mongo.Cursor, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, fmt.Errorf("good: Decode: %w", ErrNilCursor)
	}
	defer cur.Close(ctx)
	out := []T{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}
