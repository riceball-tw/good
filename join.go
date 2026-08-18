package good

// Joining two collections without a query per row is three steps: collect the
// distinct keys, fetch the other side once with "in", then index what came back
// and read the answer off the map. The middle step is already the whole of this
// package — Where("_id", "in", keys), with your Select, your Sort, your options
// — so what is missing is the first step and the last, and that is all this file
// is: [Keys], [By] and [ByAll], three functions over a slice that never touch
// the database.
//
//	posts, err := posts.Where("published", "=", true).Sort("-created_at").All(ctx)
//
//	ids := good.Keys(posts, func(p Post) bson.ObjectID { return p.AuthorID })
//	authors, err := users.Where("_id", "in", ids).Select("_id", "name").All(ctx)
//
//	byID := good.By(authors, func(u User) bson.ObjectID { return u.ID })
//	for i := range posts {
//		posts[i].Author = byID[posts[i].AuthorID]
//	}
//
// Two queries for any number of rows, and the second one is on screen where you
// can add a condition to it or read the filter it sent. What this is not is a
// relation: nothing here knows that a post has an author, so there is no
// registry to declare it in, no lazy load waiting to fire inside a template, and
// no identity map deciding which copy of a document is the real one.

// Keys collects the distinct keys of rows, in first-seen order, ready to hand to
// an "in" query.
//
// Zero keys are left out. An empty string, a zero [go.mongodb.org/mongo-driver/v2/bson.ObjectID]
// or a 0 is an absent reference rather than one to look up, and asking the
// server for it would match documents that happen to store the zero value.
//
// The result is never nil, and a length of zero means there is nothing to fetch.
// That case is left to the caller on purpose: "in" with no values is a legal
// query that matches nothing, so skipping it is a round trip saved rather than a
// correctness fix, and only the caller knows whether the rest of the work is
// still worth doing.
//
//	ids := good.Keys(posts, func(p Post) bson.ObjectID { return p.AuthorID })
//	if len(ids) == 0 {
//		return posts, nil
//	}
func Keys[T any, K comparable](rows []T, key func(T) K) []K {
	var zero K
	seen := make(map[K]struct{}, len(rows))
	out := make([]K, 0, len(rows))
	for _, row := range rows {
		k := key(row)
		if k == zero {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	return out
}

// By indexes rows by key, for the side of a join that holds one document per
// key: a belongs-to, or a one-to-one.
//
// Two rows sharing a key means the last one wins, because a map has room for one
// and silently keeping either is the wrong answer to a question about a
// one-to-many. Use [ByAll] when a key can repeat.
//
// The map is never nil, and a missing key reads back as the zero value of T,
// which is the same thing an unresolved reference should look like:
//
//	byID := good.By(authors, func(u User) bson.ObjectID { return u.ID })
//	for i := range posts {
//		posts[i].Author = byID[posts[i].AuthorID] // zero User when absent
//	}
func By[T any, K comparable](rows []T, key func(T) K) map[K]T {
	out := make(map[K]T, len(rows))
	for _, row := range rows {
		out[key(row)] = row
	}
	return out
}

// ByAll groups rows by key, for the side of a join that holds many documents per
// key: a has-many, where the foreign key lives on the child.
//
// Each group keeps the order the rows arrived in, so a [Query.Sort] on the query
// that fetched them is the order inside every group.
//
// The map is never nil. A key with no rows is absent rather than an empty slice,
// so a lookup gives a nil slice — which ranges, appends and JSON-encodes as
// null. Assign into a field with `json:"...,omitempty"`, or reach for
// `cmp.Or(group, []Comment{})` if the response must show `[]`.
//
//	byPost := good.ByAll(comments, func(c Comment) bson.ObjectID { return c.PostID })
//	for i := range posts {
//		posts[i].Comments = byPost[posts[i].ID]
//	}
func ByAll[T any, K comparable](rows []T, key func(T) K) map[K][]T {
	out := make(map[K][]T, len(rows))
	for _, row := range rows {
		k := key(row)
		out[k] = append(out[k], row)
	}
	return out
}
