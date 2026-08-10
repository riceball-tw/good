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
	name := strings.ToLower(strings.TrimSpace(op))
	switch name {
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
	case "contains", "starts with", "startswith", "ends with", "endswith", "like":
		return text(name, value)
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

// andList returns the existing $and branches, ready to append to. Nothing in
// this package writes $and in any shape other than []any, and an unrecognised
// shape is kept as a single branch rather than dropped.
func andList(m bson.M) []any {
	switch v := m["$and"].(type) {
	case nil:
		return nil
	case []any:
		return v
	default:
		return []any{v}
	}
}
