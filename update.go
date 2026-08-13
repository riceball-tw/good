package good

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Update is an update document being built: MongoDB update operators and the
// fields each one touches.
//
//	u := good.Set(bson.M{"name": "Ada"}).Inc("version", 1)
//	// {"$set": {"name": "Ada"}, "$inc": {"version": 1}}
//
// The zero value is ready to use, so every operator is reachable without a
// package-level constructor:
//
//	var u good.Update
//	u.Mul("price", 2).CurrentDate("updated_at")
//
// Like a [Query], an Update is mutable: each method changes it and returns it,
// so one belongs to one write and is not safe to share across goroutines.
// Errors made while building are recorded and reported by [Update.Err] and by
// the write terminal it is passed to, so the chain stays flat.
//
// An operator with no method here goes through [Update.Op], which checks only
// that the name is an operator, not which one:
//
//	u.Op("$bit", bson.M{"flags": bson.M{"or": 4}})
//
// And an update need not be built here at all — every write terminal takes an
// any, so a hand-written bson.M or an aggregation pipeline goes straight to the
// driver:
//
//	users.Where("_id", "=", id).UpdateOne(ctx, bson.M{"$set": bson.M{"name": "Ada"}})
//
// The documents an Update holds are its own, so the bson.M handed to [Update.Set]
// can be reused or changed afterwards without changing the update. The values
// inside it are shared, exactly as [Query.Where] shares the values in a filter.
//
// Every method takes a pointer, so build through one: an Update copied by value
// is half a copy, sharing the document it has built so far but carrying its own
// error. Building on the copy writes fields both of them then hold, while an
// error it records is reported by neither the original nor the write the
// original is passed to. Pass the *Update along instead of the Update.
type Update struct {
	doc bson.M
	err error
}

// Set replaces the value of each named field, creating one that does not exist
// yet. Called twice for the same field, the later value wins, as an assignment
// does.
func Set(fields bson.M) *Update { return new(Update).Set(fields) }

// Set is the chaining form of [Set].
func (u *Update) Set(fields bson.M) *Update { return u.op("Set", "$set", fields) }

// SetOnInsert sets fields only when an upsert ends up inserting, so it is how a
// created_at survives an [Query.Upsert] that turns out to be an update.
func SetOnInsert(fields bson.M) *Update { return new(Update).SetOnInsert(fields) }

// SetOnInsert is the chaining form of [SetOnInsert].
func (u *Update) SetOnInsert(fields bson.M) *Update {
	return u.op("SetOnInsert", "$setOnInsert", fields)
}

// Unset removes the named fields from the document.
//
// MongoDB's $unset takes a value for every field and ignores it; this fills in
// the empty string, so the placeholder is not something you have to remember.
func Unset(fields ...string) *Update { return new(Update).Unset(fields...) }

// Unset is the chaining form of [Unset].
func (u *Update) Unset(fields ...string) *Update {
	return u.op("Unset", "$unset", flag(fields, ""))
}

// Inc adds n to a numeric field, atomically — no read first, so two callers
// incrementing at once both count. A negative n subtracts.
func Inc(field string, n any) *Update { return new(Update).Inc(field, n) }

// Inc is the chaining form of [Inc].
func (u *Update) Inc(field string, n any) *Update {
	return u.op("Inc", "$inc", bson.M{field: n})
}

// Mul multiplies a numeric field by n, atomically.
func (u *Update) Mul(field string, n any) *Update {
	return u.op("Mul", "$mul", bson.M{field: n})
}

// Min sets the field to v only if v is smaller than what is stored, so a
// concurrent write of a smaller value is not undone.
func (u *Update) Min(field string, v any) *Update {
	return u.op("Min", "$min", bson.M{field: v})
}

// Max sets the field to v only if v is larger than what is stored.
func (u *Update) Max(field string, v any) *Update {
	return u.op("Max", "$max", bson.M{field: v})
}

// Rename moves a field, keeping its value. A document that does not have the
// field is left alone rather than reported.
func (u *Update) Rename(from, to string) *Update {
	if err := checkField("Rename", to); err != nil {
		return u.fail(err)
	}
	return u.op("Rename", "$rename", bson.M{from: to})
}

// CurrentDate stamps fields with the server's clock, which is the point: the
// time written is the server's, not that of whichever machine sent the update.
func (u *Update) CurrentDate(fields ...string) *Update {
	return u.op("CurrentDate", "$currentDate", flag(fields, true))
}

// Push appends to an array field. Several values are appended as several
// elements, so Push("tags", "a", "b") adds two:
//
//	u.Push("tags", "a", "b") // {"$push": {"tags": {"$each": ["a", "b"]}}}
//
// One value is appended as itself, which is why Push("tags", []string{"a", "b"})
// appends a single element that is an array. Spread the slice — Push("tags",
// vals...) — to append its elements.
//
// Pushing to the same field twice adds up rather than the second call replacing
// the first: MongoDB allows one entry per field per operator, so overwriting
// would silently drop the earlier values.
func Push(field string, values ...any) *Update { return new(Update).Push(field, values...) }

// Push is the chaining form of [Push].
func (u *Update) Push(field string, values ...any) *Update {
	return u.each("Push", "$push", field, values)
}

// AddToSet appends to an array field, skipping values the array already holds.
// Values accumulate across calls, as with [Update.Push].
func (u *Update) AddToSet(field string, values ...any) *Update {
	return u.each("AddToSet", "$addToSet", field, values)
}

// Pull removes every array element matching a value or a condition:
//
//	u.Pull("tags", "draft")
//	u.Pull("scores", bson.M{"$lt": 60})
//
// Called twice for the same field the later condition wins, since two conditions
// cannot share one $pull entry. Use [Update.PullAll] to remove several values.
func (u *Update) Pull(field string, match any) *Update {
	return u.op("Pull", "$pull", bson.M{field: match})
}

// PullAll removes every element equal to one of values. Values accumulate across
// calls, as with [Update.Push].
func (u *Update) PullAll(field string, values ...any) *Update {
	return u.list("PullAll", "$pullAll", field, values)
}

// PopFirst removes the first element of an array field. MongoDB spells this
// $pop: -1, which reads backwards from every other direction in the query
// language, so it gets a name instead.
func (u *Update) PopFirst(field string) *Update {
	return u.op("PopFirst", "$pop", bson.M{field: -1})
}

// PopLast removes the last element of an array field.
func (u *Update) PopLast(field string) *Update {
	return u.op("PopLast", "$pop", bson.M{field: 1})
}

// PushSlice keeps only the first n elements of the array after [Update.Push]
// runs, or the last n when n is negative — MongoDB's $slice, for a capped
// array such as a log kept to its most recent entries:
//
//	u.Push("log", entry).PushSlice("log", -100) // push, then keep the last 100
//
// $slice only takes effect alongside $each, which the server requires and
// this adds on its own if [Update.Push] was never called for the field, so
// PushSlice("log", -100) with no push at all still trims what is stored.
// PushSlice called again for the same field replaces the n, as [Update.Set]
// replaces a value.
func (u *Update) PushSlice(field string, n int) *Update {
	return u.pushMod("PushSlice", field, "$slice", n)
}

// PushSort orders the array before [Update.PushSlice] trims it — MongoDB's
// $sort, which like $slice needs $each alongside it and gets one the same way.
// sort is 1 or -1 to sort the elements themselves, or a bson.D such as
// bson.D{{Key: "score", Value: -1}} to sort array elements that are documents
// by one of their fields.
func (u *Update) PushSort(field string, sort any) *Update {
	return u.pushMod("PushSort", field, "$sort", sort)
}

// PushPosition inserts at index n instead of appending, counting from the end
// of the array when n is negative — MongoDB's $position, needing $each
// alongside it as [Update.PushSlice] does.
func (u *Update) PushPosition(field string, n int) *Update {
	return u.pushMod("PushPosition", field, "$position", n)
}

// Op merges fields under an update operator this package has no method for.
// Every other method is this with the operator filled in.
//
//	u.Op("$bit", bson.M{"flags": bson.M{"or": 4}})
//
// The operator name must begin with "$" — [ErrBadUpdateOp] otherwise, since the
// driver rejects an update document whose first key does not — but which
// operator it is goes unchecked: an operator this package does not know about is
// the reason Op exists.
func (u *Update) Op(op string, fields bson.M) *Update { return u.op("Op", op, fields) }

// Err reports the first error recorded while building the update. Every write
// terminal reports it too, so checking here is optional.
func (u *Update) Err() error { return u.err }

// Doc returns the update document as built so far, or nil if nothing has been
// set. Log it, assert on it in a test, or hand it to a driver call this package
// does not wrap.
//
// It is the update's own map, not a copy: writing to it changes the update. The
// documents under each operator belong to the update, so replacing one with a
// value that is not a bson.M means a later call for that operator overwrites it.
func (u *Update) Doc() bson.M { return u.doc }

// op merges fields under an operator, recording the first thing wrong with them.
// call is the exported method to name in the error.
func (u *Update) op(call, op string, fields bson.M) *Update {
	if !strings.HasPrefix(op, "$") {
		return u.fail(fmt.Errorf("good: %s(%q): %w", call, op, ErrBadUpdateOp))
	}
	if len(fields) == 0 {
		return u.fail(fmt.Errorf("good: %s: %w", call, ErrEmptyUpdate))
	}
	// Sorted so that a call with two bad field names reports the same one every
	// time; Go randomises map iteration.
	for _, f := range slices.Sorted(maps.Keys(fields)) {
		if err := checkField(call, f); err != nil {
			return u.fail(err)
		}
	}
	maps.Copy(u.opDoc(op), fields)
	return u
}

// each merges values into an operator that takes one value or a $each document,
// which is $push and $addToSet.
func (u *Update) each(call, op, field string, values []any) *Update {
	return u.accumulate(call, op, field, values, mergeEach)
}

// list merges values into an operator that takes a plain array, which is
// $pullAll.
func (u *Update) list(call, op, field string, values []any) *Update {
	return u.accumulate(call, op, field, values, mergeList)
}

// accumulate adds values to whatever the operator already holds for the field,
// so repeated calls add up instead of the last one winning.
func (u *Update) accumulate(
	call, op, field string,
	values []any,
	combine func(prev any, values []any) any,
) *Update {
	if err := checkField(call, field); err != nil {
		return u.fail(err)
	}
	if len(values) == 0 {
		return u.fail(fmt.Errorf("good: %s(%q): %w", call, field, ErrEmptyUpdate))
	}
	doc := u.opDoc(op)
	doc[field] = combine(doc[field], values)
	return u
}

// mergeEach builds the value for $push and $addToSet: one value on its own,
// several under $each.
func mergeEach(prev any, values []any) any {
	switch p := prev.(type) {
	case nil:
		if len(values) == 1 {
			return values[0]
		}
		return bson.M{"$each": slices.Clone(values)}
	case bson.M:
		// $each already there, so append to it — keeping any $position, $slice
		// or $sort alongside it. The copy is because p may be a document the
		// caller passed to Op, and this package does not write into those.
		//
		// The $each it holds is read through [elems], since a document that
		// arrived through Op can spell its array as a bson.A or any other slice
		// kind; treating one of those as "no $each here" would wrap the whole
		// operator document as a single element and lose the values in it.
		if have, ok := p["$each"]; ok {
			next := bson.M{}
			maps.Copy(next, p)
			next["$each"] = append(elems(have), values...)
			return next
		}
	case bson.D:
		// The same document, in the shape Op also takes. The key order is the
		// caller's, so $each is replaced where it stands.
		for i, e := range p {
			if e.Key == "$each" {
				next := slices.Clone(p)
				next[i].Value = append(elems(e.Value), values...)
				return next
			}
		}
	}
	// Anything else stored for this field becomes the first element — including a
	// slice, which is one element for the reason [Update.Push] documents.
	return bson.M{"$each": append([]any{prev}, values...)}
}

// mergeList builds the value for $pullAll, which is a plain array — of any slice
// kind, when it came from [Update.Op], so it is read through [elems] too.
func mergeList(prev any, values []any) any {
	if prev == nil {
		return slices.Clone(values)
	}
	return append(elems(prev), values...)
}

// pushMod sets one of $push's modifiers — $slice, $sort or $position — on
// whatever the field's $push entry holds so far, shared by [Update.PushSlice],
// [Update.PushSort] and [Update.PushPosition].
func (u *Update) pushMod(call, field, key string, value any) *Update {
	if err := checkField(call, field); err != nil {
		return u.fail(err)
	}
	doc := u.opDoc("$push")
	m := withEach(doc[field])
	m[key] = value
	doc[field] = m
	return u
}

// withEach returns field's $push entry with an $each in it, wrapping a bare
// pushed value — or nothing pushed at all — as $each holds one, since the
// server requires $each alongside $slice, $sort and $position whether or not
// [Update.Push] was ever called for the field.
//
// A prev already in $each form keeps every other key it has — $slice, $sort,
// $position set by an earlier call, or one [Update.Op] wrote directly — the
// same way [mergeEach] does, and the array is read through [elems] for the
// same reason: a caller who reached the field through Op may have written it
// as a bson.A or any other slice kind.
func withEach(prev any) bson.M {
	switch p := prev.(type) {
	case nil:
		return bson.M{"$each": []any{}}
	case bson.M:
		if have, ok := p["$each"]; ok {
			next := bson.M{}
			maps.Copy(next, p)
			next["$each"] = elems(have)
			return next
		}
	case bson.D:
		for _, e := range p {
			if e.Key == "$each" {
				next := bson.M{}
				for _, kv := range p {
					next[kv.Key] = kv.Value
				}
				next["$each"] = elems(e.Value)
				return next
			}
		}
	}
	return bson.M{"$each": []any{prev}}
}

// opDoc returns the document under op, creating it — and the update's own map —
// on first use, so the zero value of an Update is ready to build with.
func (u *Update) opDoc(op string) bson.M {
	if u.doc == nil {
		u.doc = bson.M{}
	}
	doc, _ := u.doc[op].(bson.M)
	if doc == nil {
		doc = bson.M{}
		u.doc[op] = doc
	}
	return doc
}

// fail records the first error and keeps the chain going, as [Query] does.
func (u *Update) fail(err error) *Update {
	if u.err == nil {
		u.err = err
	}
	return u
}

// flag builds the field document for the operators whose value is a placeholder
// MongoDB requires and ignores ($unset) or a constant ($currentDate).
func flag[V any](fields []string, v V) bson.M {
	m := bson.M{}
	for _, f := range fields {
		m[f] = v
	}
	return m
}

// updateDoc unwraps an [Update] so that an error recorded while building it
// surfaces from the write terminal, the way one recorded on the query does.
// Anything else — a bson.M, a bson.D, an aggregation pipeline — goes to the
// driver untouched.
func updateDoc(call string, update any) (any, error) {
	var u *Update
	switch t := update.(type) {
	case *Update:
		u = t
	case Update:
		u = &t
	default:
		return update, nil
	}
	if err := u.Err(); err != nil {
		return nil, err
	}
	if len(u.doc) == 0 {
		return nil, fmt.Errorf("good: %s: %w", call, ErrEmptyUpdate)
	}
	return u.doc, nil
}
