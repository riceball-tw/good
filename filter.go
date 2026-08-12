package good

import (
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// cond turns one (operator, value) pair into the value that goes under a field
// key. Equality returns the value itself, so the filter reads the way you would
// have written it by hand: {"status": "active"}, not {"status": {"$eq": ...}}.
func cond(op string, value any) (any, error) {
	name := strings.TrimSpace(op)

	// A $-prefixed operator is passed through exactly as spelled, so an operator
	// this package has never heard of still works — {"loc": {"$near": ...}} —
	// and a new one in the next server release needs no release here.
	//
	// The case is kept, because the server's own names are camelCase and it
	// rejects the rest: verified against mongo:8, "$elemmatch" is "unknown
	// operator: $elemmatch". That is also what a typo becomes, "$gtee" and all,
	// so the sigil is the caller saying "this name is mine to get right"; a word
	// is still checked against the table below.
	if strings.HasPrefix(name, "$") {
		return bson.M{name: value}, nil
	}

	lower := strings.ToLower(name)
	switch lower {
	case "=", "==", "eq":
		return value, nil
	case "!=", "<>", "ne":
		return bson.M{"$ne": value}, nil
	case ">", "gt":
		return bson.M{"$gt": value}, nil
	case ">=", "gte":
		return bson.M{"$gte": value}, nil
	case "<", "lt":
		return bson.M{"$lt": value}, nil
	case "<=", "lte":
		return bson.M{"$lte": value}, nil
	case "in":
		return bson.M{"$in": value}, nil
	case "nin", "not in":
		return bson.M{"$nin": value}, nil
	// The array and meta operators pass their value through, as in and nin do:
	// the server rejects a wrong one loudly and says which — measured against
	// mongo:8, {"$size": "1"} is "Failed to parse $size. Expected a number",
	// {"$all": "x"} is "$all needs an array", {"$type": "banana"} is "Unknown
	// type name alias" and {"$mod": 2} is "malformed mod, needs to be an array".
	// A build-time check would only repeat them. exists is the exception, and
	// [existsCond] says why.
	case "all":
		return bson.M{"$all": value}, nil
	case "size":
		return bson.M{"$size": value}, nil
	case "exists":
		return existsCond(value)
	case "type":
		return bson.M{"$type": value}, nil
	case "mod":
		return bson.M{"$mod": value}, nil
	case "elemmatch", "elem match":
		return bson.M{"$elemMatch": value}, nil
	case "contains", "starts with", "startswith", "ends with", "endswith", "like":
		return text(lower, value)
	case "regex":
		// Raw and unmodified, down to the flags: this is the escape hatch the
		// quoting operators are built on, so anything added here would be a
		// pattern the caller did not write. See [Query.Where] for what that
		// costs and how to add flags on purpose.
		return bson.M{"$regex": value}, nil
	default:
		return nil, fmt.Errorf("%w %q", ErrBadOperator, op)
	}
}

// existsCond builds the $exists document, which takes true or false and nothing
// else here.
//
// MongoDB itself takes any value and reads it for truthiness, in BSON terms
// rather than Go or JavaScript ones. Measured against mongo:8, both
// {"$exists": "false"} and {"$exists": ""} match the documents that *have* the
// field, exactly as true does — so a value that arrived as text from a query
// string answers the opposite question, with no error anywhere. That is the
// silent wrong answer this package refuses, and unlike the operators above it
// cannot be left to the server, because the server is happy with it.
//
// A named bool type is a bool, the way a named string type is a pattern in
// [pattern]. A caller who wants the truthiness rule has the $-passthrough:
// Where("email", "$exists", 1).
func existsCond(v any) (any, error) {
	if b, ok := v.(bool); ok {
		return bson.M{"$exists": b}, nil
	}
	if rv := reflect.ValueOf(v); rv.IsValid() && rv.Kind() == reflect.Bool {
		return bson.M{"$exists": rv.Bool()}, nil
	}
	return nil, fmt.Errorf("%w, got %T", ErrBadExists, v)
}

// text builds the operator document for one of the quoting string operators.
// Every metacharacter in the pattern is a literal, and the match ignores case,
// so the value can come straight from a search box.
//
// The pattern is built here rather than passed through because a search term is
// the value most likely to arrive from outside the program: "C++" typed into a
// box that reached $regex unquoted is a "missing argument" error from the server
// at best, and a pattern that means something else at worst.
func text(op string, value any) (any, error) {
	p, err := pattern(value)
	if err != nil {
		return nil, err
	}
	switch op {
	case "contains":
		return insensitive(regexp.QuoteMeta(p)), nil
	case "starts with", "startswith":
		return insensitive("^" + regexp.QuoteMeta(p)), nil
	case "ends with", "endswith":
		return insensitive(regexp.QuoteMeta(p) + "$"), nil
	default: // like
		return insensitive(sqlLike(p)), nil
	}
}

// insensitive is the operator document the quoting operators share: the pattern
// they built, matched without regard to case. The two keys travel together, so
// two of these on one field cannot share a field document and [merge] puts the
// second under $and, as it does for any other repeated operator.
func insensitive(re string) bson.M {
	return bson.M{"$regex": re, "$options": "i"}
}

// pattern returns the text a quoting string operator matches on. A string is
// used as it stands, including a named string type, since that is text too.
//
// Anything else is [ErrBadPattern] rather than the fmt.Sprint of itself. A
// formatted value is quoted like any other pattern, so it becomes a legal filter
// that runs and matches nothing: a bson.M handed to "contains" would be searched
// for as the literal "map[$gt:3]". A number that really is meant as text is
// fmt.Sprint at the call site, where the conversion is visible.
//
// This is the opposite of what [objectID] does with a non-string, and for the
// same reason. There, another type is another kind of key, and using it as given
// is the only thing it could mean. Here, another type is not a pattern at all.
func pattern(v any) (string, error) {
	if s, ok := v.(string); ok {
		return s, nil
	}
	if rv := reflect.ValueOf(v); rv.IsValid() && rv.Kind() == reflect.String {
		return rv.String(), nil
	}
	return "", fmt.Errorf("%w, got %T", ErrBadPattern, v)
}

// sqlLike translates an SQL LIKE pattern into an anchored regular expression,
// quoting everything that is not a wildcard: % is any run of characters, _ is
// any single one, and a regex metacharacter in the input is a literal.
//
// Anchoring is what makes the wildcards mean anything. Unanchored, "bob%" and
// "bob" would both match "bobby", and the pattern would be a substring search
// wearing LIKE syntax.
func sqlLike(pattern string) string {
	var sb strings.Builder
	sb.WriteByte('^')
	for _, r := range pattern {
		switch r {
		case '%':
			sb.WriteString(".*")
		case '_':
			sb.WriteByte('.')
		default:
			sb.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	sb.WriteByte('$')
	return sb.String()
}

// objectID turns the value handed to Query.ID into the value that goes under
// "_id". A string must be a 24-character hex ObjectID and becomes one; any other
// type is used as given, which keeps integer, UUID and custom key types working
// — including a named string type, which is not a string here.
//
// A string that is not a hex ObjectID is refused rather than kept as a literal.
// Keeping it would make the shape of the string decide the meaning of the query,
// and a wrong guess is invisible: the filter is legal, so the server runs it and
// matches nothing.
//
// The driver's own error is not passed on. It distinguishes bad length from bad
// characters, which the caller cannot act on differently.
func objectID(id any) (any, error) {
	s, ok := id.(string)
	if !ok {
		return id, nil
	}
	oid, err := bson.ObjectIDFromHex(s)
	if err != nil {
		return nil, fmt.Errorf(`%w; for a string _id use Where("_id", "=", id)`, ErrBadID)
	}
	return oid, nil
}

// merge adds {field: value} to m, keeping whatever is already there.
//
// Two conditions on one field share an operator document when they can
// ({"age": {"$gte": 18, "$lt": 65}}); when they cannot — an equality, or the
// same operator twice — the newcomer goes into a top-level $and instead.
// Merging blindly would drop one of them, which reads as a working query
// returning the wrong rows.
func merge(m bson.M, field string, value any) {
	prev, exists := m[field]
	if !exists {
		m[field] = value
		return
	}

	prevDoc, prevOK := prev.(bson.M)
	newDoc, newOK := value.(bson.M)
	if prevOK && newOK && isOperatorDoc(prevDoc) && isOperatorDoc(newDoc) && !overlaps(prevDoc, newDoc) {
		// A third document rather than a write into prevDoc: an equality stores
		// the caller's value as it stands, so prevDoc may be a map the caller
		// owns and still uses. This package writes only into containers it
		// built itself.
		merged := make(bson.M, len(prevDoc)+len(newDoc))
		maps.Copy(merged, prevDoc)
		maps.Copy(merged, newDoc)
		m[field] = merged
		return
	}

	m["$and"] = append(andList(m), bson.M{field: value})
}

// isOperatorDoc reports whether every key in d is a $-operator, which is what
// makes d safe to merge another condition into. A document of plain field names
// is a value to match exactly, and merging into it would change its meaning.
func isOperatorDoc(d bson.M) bool {
	if len(d) == 0 {
		return false
	}
	for k := range d {
		if !strings.HasPrefix(k, "$") {
			return false
		}
	}
	return true
}

func overlaps(a, b bson.M) bool {
	for k := range b {
		if _, ok := a[k]; ok {
			return true
		}
	}
	return false
}

// setKey adds {field: value} to a projection or sort document, in the order
// fields were first named — the driver marshals a bson.D as written, and MongoDB
// rejects either document if it names a key twice: "Path collision at _id" for a
// projection, "$sort key must not contain duplicate keys" for a sort.
//
// Naming a field again therefore overwrites its value where it already is, which
// is what makes Select("name", "_id") followed by Omit("_id") mean
// {"name": 1, "_id": 0} rather than a document with two _id keys, and
// Sort("a", "b") followed by Sort("-a") mean {a: -1, b: 1} with a still primary.
func setKey(d bson.D, field string, value int) bson.D {
	for i := range d {
		if d[i].Key == field {
			d[i].Value = value
			return d
		}
	}
	return append(d, bson.E{Key: field, Value: value})
}

// sortKey parses one compact sort spec into a field name and a direction: a
// leading "-" is descending, "+" or no sign ascending. Spaces around the spec
// and around the name are forgiven, so "- name" sorts by "name".
//
// A spec with no name left — "", "   ", "-", "+ " — is [ErrEmptyField]: an empty
// sort document is no sort at all, which would read as sorting that silently did
// nothing. A name beginning with "$" is [ErrReservedField], as in [Query.Where]
// and [Query.Select].
func sortKey(spec string) (string, int, error) {
	s := strings.TrimSpace(spec)
	dir := 1
	switch {
	case s == "":
		return "", 0, fmt.Errorf("good: Sort: %w", ErrEmptyField)
	case s[0] == '-':
		dir, s = -1, strings.TrimSpace(s[1:])
	case s[0] == '+':
		s = strings.TrimSpace(s[1:])
	}
	if s == "" {
		return "", 0, fmt.Errorf("good: Sort(%q): %w", spec, ErrEmptyField)
	}
	if strings.HasPrefix(s, "$") {
		return "", 0, fmt.Errorf("good: Sort(%q): %w", spec, ErrReservedField)
	}
	return s, dir, nil
}

// andList returns the existing $and branches, ready to append to.
//
// [merge] writes []any, but [Query.Raw] lets a caller hand over any shape at
// all, so the value is read through [elems]: a bson.A read as one opaque branch
// builds {"$and": [[...]]}, which the server rejects.
func andList(m bson.M) []any {
	v, ok := m["$and"]
	if !ok || v == nil {
		return nil
	}
	return elems(v)
}

// elems reads an array a caller may have handed over in any shape, as the value
// of $and, $each or $pullAll.
//
// Every slice kind is read through reflection: bson.A is a named type and would
// not match a case []any, so a type switch drops it into the "not an array"
// branch and nests it one level deeper than the server accepts. A value that is
// not a slice is kept as the single element it stands for rather than dropped —
// a document where an array belongs is the caller's mistake, and the server
// names it either way.
//
// The result is always a new slice, so appending to it never writes into an
// array the caller passed to [Query.Raw] or [Update.Op] and may still be
// holding. That keeps merge's rule true: this package writes only into
// containers it built itself.
func elems(v any) []any {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return nil
	}
	if k := rv.Kind(); k != reflect.Slice && k != reflect.Array {
		return []any{v}
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}
	return out
}
