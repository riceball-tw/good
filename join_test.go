package good_test

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/riceball-tw/good"
)

// The two shapes a join has: the foreign key on the parent (Post.AuthorID, a
// belongs-to, resolved with By) and on the child (Comment.PostID, a has-many,
// resolved with ByAll).
type Post struct {
	ID       bson.ObjectID `bson:"_id,omitempty"`
	AuthorID bson.ObjectID `bson:"author_id,omitempty"`
	Title    string        `bson:"title"`
}

type Comment struct {
	ID     bson.ObjectID `bson:"_id,omitempty"`
	PostID bson.ObjectID `bson:"post_id,omitempty"`
	Body   string        `bson:"body"`
}

// oid makes a distinct, readable ObjectID per test row: oid(1) is
// 000000000000000000000001.
func oid(n byte) bson.ObjectID {
	var id bson.ObjectID
	id[len(id)-1] = n
	return id
}

func TestKeys(t *testing.T) {
	tests := []struct {
		name string
		rows []Post
		want []bson.ObjectID
	}{
		{
			"first-seen order, so the query is the same on every run",
			[]Post{{AuthorID: oid(2)}, {AuthorID: oid(1)}, {AuthorID: oid(3)}},
			[]bson.ObjectID{oid(2), oid(1), oid(3)},
		},
		{
			"a key shared by many rows is asked for once",
			[]Post{{AuthorID: oid(1)}, {AuthorID: oid(2)}, {AuthorID: oid(1)}},
			[]bson.ObjectID{oid(1), oid(2)},
		},
		{
			"a zero key is an absent reference, not one to look up",
			[]Post{{AuthorID: oid(1)}, {}, {AuthorID: oid(2)}},
			[]bson.ObjectID{oid(1), oid(2)},
		},
		{
			"nothing but zero keys leaves nothing to fetch",
			[]Post{{}, {}},
			[]bson.ObjectID{},
		},
		{
			"no rows, and the result is still not nil",
			nil,
			[]bson.ObjectID{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eq(t, good.Keys(tt.rows, func(p Post) bson.ObjectID { return p.AuthorID }), tt.want)
		})
	}
}

func TestKeysOtherKeyTypes(t *testing.T) {
	// The zero value skipped is the key type's own, not just a zero ObjectID.
	eq(t, good.Keys([]User{{Email: "ada@example.com"}, {}}, func(u User) string { return u.Email }),
		[]string{"ada@example.com"})
	eq(t, good.Keys([]User{{Age: 36}, {Age: 0}, {Age: 36}}, func(u User) int { return u.Age }),
		[]int{36})
}

func TestBy(t *testing.T) {
	authors := []User{
		{ID: oid(1), Name: "Ada"},
		{ID: oid(2), Name: "Bob"},
	}
	byID := good.By(authors, func(u User) bson.ObjectID { return u.ID })

	eq(t, byID[oid(1)].Name, "Ada")
	eq(t, byID[oid(2)].Name, "Bob")

	// A reference that resolved to nothing reads back as the zero document,
	// which is what an unresolved reference should look like.
	eq(t, byID[oid(9)], User{})
	eq(t, len(byID), 2)
}

func TestByKeepsTheLastOfADuplicate(t *testing.T) {
	// A map has room for one. Documented, and the reason ByAll exists.
	byID := good.By([]User{
		{ID: oid(1), Name: "first"},
		{ID: oid(1), Name: "last"},
	}, func(u User) bson.ObjectID { return u.ID })

	eq(t, len(byID), 1)
	eq(t, byID[oid(1)].Name, "last")
}

func TestByEmptyIsNotNil(t *testing.T) {
	byID := good.By(nil, func(u User) bson.ObjectID { return u.ID })
	if byID == nil {
		t.Fatal("By returned a nil map")
	}
	eq(t, len(byID), 0)
}

func TestByAll(t *testing.T) {
	// Sorted by the query that fetched them; each group must keep that order.
	comments := []Comment{
		{PostID: oid(1), Body: "first on one"},
		{PostID: oid(2), Body: "only on two"},
		{PostID: oid(1), Body: "second on one"},
	}
	byPost := good.ByAll(comments, func(c Comment) bson.ObjectID { return c.PostID })

	eq(t, bodies(byPost[oid(1)]), []string{"first on one", "second on one"})
	eq(t, bodies(byPost[oid(2)]), []string{"only on two"})

	// A key with no rows is absent, so the lookup is a nil slice: it ranges and
	// appends like an empty one.
	eq(t, len(byPost), 2)
	eq(t, byPost[oid(9)], []Comment(nil))
	for range byPost[oid(9)] {
		t.Fatal("ranged over a group that has no rows")
	}
}

func TestByAllEmptyIsNotNil(t *testing.T) {
	byPost := good.ByAll(nil, func(c Comment) bson.ObjectID { return c.PostID })
	if byPost == nil {
		t.Fatal("ByAll returned a nil map")
	}
	eq(t, len(byPost), 0)
}

// TestJoinBuildsOneInQuery is the point of Keys: whatever the rows look like,
// the second query is one "in" with the distinct keys, and it is a query like
// any other — inspectable without a server.
func TestJoinBuildsOneInQuery(t *testing.T) {
	posts := []Post{
		{AuthorID: oid(1)},
		{AuthorID: oid(2)},
		{AuthorID: oid(1)},
		{},
	}

	ids := good.Keys(posts, func(p Post) bson.ObjectID { return p.AuthorID })
	q := good.NewQuery[User]().Where("_id", "in", ids).Select("name")

	eq(t, q.Filter(), bson.M{"_id": bson.M{"$in": []bson.ObjectID{oid(1), oid(2)}}})
	eq(t, q.Projection(), bson.D{{Key: "name", Value: 1}})
	eq(t, q.Err(), nil)
}

func bodies(cs []Comment) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Body)
	}
	return out
}
