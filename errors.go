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
	ErrBadOperator = errors.New("unknown operator")

	// ErrEmptyField means a field name was blank. MongoDB accepts "" as a field
	// name, so without this check the server would take the query and match
	// nothing.
	ErrEmptyField = errors.New("empty field name")

	// ErrReservedField means a field name began with "$". Those names belong to
	// the query language, not to your documents: a stored field spelled that
	// way cannot be matched by naming it, and "$and" in particular is the key
	// this package puts its own conditions under.
	ErrReservedField = errors.New("reserved field name")

	// ErrNoCollection means a query built by [NewQuery] reached a terminal
	// method. Such a query can be built and inspected, but not run.
	ErrNoCollection = errors.New("query has no collection")

	// ErrNilCursor means [Decode] was handed a nil cursor and no error. The
	// driver never does that — it returns one or the other — so this is a
	// caller mistake, reported rather than turned into an empty result that
	// would read as "nothing matched".
	ErrNilCursor = errors.New("nil cursor")
)
