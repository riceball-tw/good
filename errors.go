package good

import "errors"

// The sentinel errors this package returns, for use with [errors.Is].
//
// They carry no "good: " prefix of their own: every error handed back to a
// caller is wrapped with one, along with the call that caused it, so
//
//	good: Where("age", "bogus"): unknown operator "bogus"
//
// reads as one sentence rather than repeating the package name twice.
var (
	// ErrBadOperator means [Query.Where] was given an operator this package
	// does not know. An unknown operator is never treated as equality — that
	// would turn a typo into a query which silently matches the wrong
	// documents.
	//
	// An operator beginning with "$" is not checked at all: it is passed to the
	// server as spelled, which is how an operator this package has no word for
	// still works. A typo in one of those is the server's error rather than this.
	ErrBadOperator = errors.New("unknown operator")

	// ErrBadExists means the "exists" operator was given a value that is not a
	// bool. MongoDB reads any other value for its truthiness and says nothing,
	// so {"$exists": "false"} — a query string parameter that was never parsed —
	// matches the documents that do have the field. For the truthiness rule on
	// purpose, pass the operator as "$exists".
	ErrBadExists = errors.New(`"exists" needs true or false`)

	// ErrBadPattern means a string operator — contains, starts with, ends with
	// or like — was given a value that is not a string. Formatting it instead
	// would quote the result and search for it: a bson.M would be looked for as
	// the literal "map[$gt:3]", a legal filter that runs and matches nothing.
	// The raw "regex" operator is not checked, since a bson.Regex is a pattern
	// too.
	ErrBadPattern = errors.New("string operator needs a string")

	// ErrEmptyOr means [Query.AnyOf] was given no filters, or one with nothing in
	// it. Both are what a branch list built from a request looks like when the
	// request carried nothing, and neither says what it appears to: the server
	// rejects an empty $or outright, while a branch of {} matches every document,
	// so a query meant to narrow returns the whole collection — and it still
	// counts as filtered for [ErrUnfilteredWrite].
	//
	// It is also what [Query.OrWhere] and [Query.OrWhereGroup] report when there
	// is nothing for their alternative to be an alternative to: a query with no
	// condition in it yet, or a group closure that built none. Both would produce
	// an $or with an empty branch, which is the same everything-matches filter.
	ErrEmptyOr = errors.New("or has nothing to match on")

	// ErrBadGroup means the closure given to [Query.WhereGroup] or
	// [Query.OrWhereGroup] was not one this package can use: it was nil, or the
	// group it built carried something other than conditions — a [Query.Sort], a
	// [Query.Select], a [Query.Omit], a [Query.Skip], a [Query.Limit] or a
	// [Query.Page].
	//
	// A group is folded into its parent as a filter and nothing else, so there is
	// nowhere for those to go. Ignoring them is the silent drop this package
	// refuses, in the same way a write refuses a skip it cannot carry: set them on
	// the query that runs, outside the closure.
	ErrBadGroup = errors.New("group must be a function that only builds conditions")

	// ErrEmptyField means a field name was blank. MongoDB accepts "" as a field
	// name, so without this check the server would take the query and match
	// nothing.
	ErrEmptyField = errors.New("empty field name")

	// ErrReservedField means a field name began with "$". Those names belong to
	// the query language, not to your documents: a stored field spelled that
	// way cannot be matched by naming it, and "$and" in particular is the key
	// this package puts its own conditions under.
	ErrReservedField = errors.New("reserved field name")

	// ErrBadID means [Query.ID] was given a string that is not a 24-character
	// hex ObjectID. Such a string is not used as a literal _id: MongoDB compares
	// types before values, so an id matched against the wrong type gives a legal
	// filter that runs and returns nothing. A collection whose _id really is a
	// string wants Where("_id", "=", id).
	ErrBadID = errors.New("not a 24-character hex ObjectID")

	// ErrMixedProjection means [Query.Select] and [Query.Omit] were combined.
	// MongoDB rejects a projection that both includes and excludes fields, and
	// it does so at query time — this catches it where the mistake was made.
	// Omit("_id") is the one exclusion allowed alongside an inclusion, and is
	// not an error.
	ErrMixedProjection = errors.New("cannot mix Select and Omit in one projection")

	// ErrBadPaging means a paging value cannot mean anything: a negative
	// [Query.Skip] or [Query.Limit], or a [Query.Page] argument below 1, or a
	// page far enough out that its skip does not fit in an int64. A page of 0 is
	// refused rather than read as the first page, and a page of 1<<62 rather than
	// read as page 1, since either usually means an unvalidated query string
	// reached the call.
	ErrBadPaging = errors.New("paging value out of range")

	// ErrUnsortedPage means [Query.Page] was used on a query with no sort. Page
	// numbers only mean something in an order, and MongoDB gives no guarantee
	// about the order of an unsorted query, so pages could overlap or skip
	// documents between one request and the next.
	ErrUnsortedPage = errors.New("paging needs a sort")

	// ErrEmptyUpdate means an [Update] would write nothing: an operator given no
	// fields, an array operator given no values, or an update with no operators
	// at all reaching a write terminal.
	//
	// The last of those the driver rejects on its own. The others the server
	// accepts: verified against mongo:8, an update of {"$set": {}} matches a
	// document, modifies nothing and returns no error — so a PATCH handler whose
	// field map came out empty would report a successful write that never
	// happened. That is the silent success this package exists not to have.
	ErrEmptyUpdate = errors.New("update has nothing to write")

	// ErrBadUpdateOp means [Update.Op] was given an operator name that does not
	// begin with "$". Only the shape is checked, not the name: an operator this
	// package has no method for is the reason Op exists.
	ErrBadUpdateOp = errors.New(`update operator must begin with "$"`)

	// ErrUnfilteredWrite means a write terminal was reached on a query with an
	// empty filter, which matches every document in the collection. Writing to
	// every document is a real request, but it is not one worth being one word
	// away from a typo: ask the embedded driver collection for it, as in
	// coll.DeleteMany(ctx, bson.M{}).
	ErrUnfilteredWrite = errors.New("write with no filter would match every document")

	// ErrPagedWrite means a write terminal was reached on a query carrying a
	// [Query.Skip], a [Query.Limit] or a [Query.Page]. No write command takes
	// either, so the server would write every match — silently ignoring a limit
	// on a delete is how a request for ten documents removes a million.
	ErrPagedWrite = errors.New("skip and limit do not apply to a write")

	// ErrSortedDelete means [Query.DeleteOne] was reached on a sorted query.
	// The delete command takes no sort, so the server would remove an arbitrary
	// match rather than the first in the order asked for — the wrong document,
	// with no error.
	ErrSortedDelete = errors.New("DeleteOne takes no sort")

	// ErrNoCollection means a query built by [NewQuery] reached a terminal
	// method. Such a query can be built and inspected, but not run.
	ErrNoCollection = errors.New("query has no collection")

	// ErrNilCursor means [Decode] was handed a nil cursor and no error. The
	// driver never does that — it returns one or the other — so this is a
	// caller mistake, reported rather than turned into an empty result that
	// would read as "nothing matched".
	ErrNilCursor = errors.New("nil cursor")
)
