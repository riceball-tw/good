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

	// ErrNoCollection means a query built by [NewQuery] reached a terminal
	// method. Such a query can be built and inspected, but not run.
	ErrNoCollection = errors.New("query has no collection")
)
