// Command example is a runnable tour of the good package: every exported
// method, run once each against a real MongoDB, printing what it did.
//
// Start a local MongoDB with the compose file next to this one:
//
//	docker compose -f example/docker-compose.yml up -d
//
// Then, from the repo root:
//
//	go run ./example
//
// When done:
//
//	docker compose -f example/docker-compose.yml down
package main

import (
	"context"
	"fmt"
	"log"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/riceball-tw/good"
)

type User struct {
	ID     bson.ObjectID `bson:"_id,omitempty"`
	Name   string        `bson:"name"`
	Age    int           `bson:"age"`
	Email  string        `bson:"email"`
	Status string        `bson:"status"`
	Tags   []string      `bson:"tags"`
	Score  int           `bson:"score"`
	Rank   int           `bson:"rank"`
	Bonus  int           `bson:"bonus"`
}

func section(title string) {
	fmt.Println()
	fmt.Println("===", title, "===")
}

func main() {
	ctx := context.Background()

	client, err := mongo.Connect(options.Client().ApplyURI("mongodb://localhost:27017"))
	if err != nil {
		log.Fatal(err)
	}
	defer client.Disconnect(ctx)

	db := client.Database("good_example")
	rawColl := db.Collection("users")
	if err := rawColl.Drop(ctx); err != nil {
		log.Fatal(err)
	}
	users := good.Coll[User](rawColl)

	// ---------------------------------------------------------------------
	section("InsertAll")
	// ---------------------------------------------------------------------
	res, err := users.InsertAll(ctx, []User{
		{Name: "Ada", Age: 36, Email: "ada@example.com", Status: "active", Tags: []string{"admin", "staff"}, Score: 91, Rank: 5, Bonus: 10},
		{Name: "Bob", Age: 17, Email: "bob@example.com", Status: "active", Tags: []string{"guest"}, Score: 40, Rank: 5, Bonus: 10},
		{Name: "Cy", Age: 41, Email: "cy@example.com", Status: "trial", Tags: []string{"staff"}, Score: 77, Rank: 5, Bonus: 10},
		{Name: "Dee", Age: 29, Email: "dee@example.com", Status: "banned", Tags: []string{}, Score: 0, Rank: 5, Bonus: 10},
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("inserted %d documents\n", len(res.InsertedIDs))

	// ---------------------------------------------------------------------
	section("Where: comparison and membership operators")
	// ---------------------------------------------------------------------
	// raw driver: cur, err := rawColl.Find(ctx, bson.M{"age": bson.M{"$gte": 18}})
	//             var adults []User; err = cur.All(ctx, &adults)
	adults, err := users.Where("age", ">=", 18).All(ctx)
	must(err)
	fmt.Println("age >= 18:", names(adults))

	// raw driver: rawColl.Find(ctx, bson.M{"name": bson.M{"$ne": "Bob"}})
	notBob, err := users.Where("name", "!=", "Bob").All(ctx)
	must(err)
	fmt.Println("name != Bob:", names(notBob))

	// raw driver: rawColl.Find(ctx, bson.M{"status": bson.M{"$in": []string{"trial", "banned"}}})
	trialOrBanned, err := users.Where("status", "in", []string{"trial", "banned"}).All(ctx)
	must(err)
	fmt.Println(`status in [trial, banned]:`, names(trialOrBanned))

	// raw driver: rawColl.Find(ctx, bson.M{"status": bson.M{"$nin": []string{"trial", "banned"}}})
	notGuestish, err := users.Where("status", "nin", []string{"trial", "banned"}).All(ctx)
	must(err)
	fmt.Println(`status nin [trial, banned]:`, names(notGuestish))

	// ---------------------------------------------------------------------
	section("Where: exists, array and text operators")
	// ---------------------------------------------------------------------
	// raw driver: rawColl.Find(ctx, bson.M{"tags": bson.M{"$size": 0}})
	hasTags, err := users.Where("tags", "size", 0).All(ctx)
	must(err)
	fmt.Println("tags size 0:", names(hasTags))

	// raw driver: rawColl.Find(ctx, bson.M{"tags": bson.M{"$all": []string{"staff"}}})
	staff, err := users.Where("tags", "all", []string{"staff"}).All(ctx)
	must(err)
	fmt.Println(`tags all [staff]:`, names(staff))

	// raw driver: rawColl.Find(ctx, bson.M{"email": bson.M{"$exists": true}})
	hasEmail, err := users.Where("email", "exists", true).All(ctx)
	must(err)
	fmt.Println("email exists:", names(hasEmail))

	// raw driver: rawColl.Find(ctx, bson.M{"name": bson.M{"$regex": "^a", "$options": "i"}})
	// (good quotes regexp.QuoteMeta(value) first, so a literal "a" cannot become a pattern)
	aNames, err := users.Where("name", "starts with", "a").All(ctx)
	must(err)
	fmt.Println(`name starts with "a":`, names(aNames))

	// raw driver: rawColl.Find(ctx, bson.M{"email": bson.M{"$regex": "example\\.com$", "$options": "i"}})
	dotCom, err := users.Where("email", "ends with", "example.com").All(ctx)
	must(err)
	fmt.Println(`email ends with "example.com":`, names(dotCom))

	// raw driver: rawColl.Find(ctx, bson.M{"email": bson.M{"$regex": "cy@", "$options": "i"}})
	contains, err := users.Where("email", "contains", "cy@").All(ctx)
	must(err)
	fmt.Println(`email contains "cy@":`, names(contains))

	// raw driver: rawColl.Find(ctx, bson.M{"name": bson.M{"$regex": "ee$", "$options": "i"}})
	// (good translates the SQL "%ee" wildcard to that regex for you)
	like, err := users.Where("name", "like", "%ee").All(ctx)
	must(err)
	fmt.Println("name like SQL pattern ending in ee:", names(like))

	// raw driver: rawColl.Find(ctx, bson.M{"name": bson.M{"$regex": "^[AB]"}})
	regex, err := users.Where("name", "regex", "^[AB]").All(ctx)
	must(err)
	fmt.Println(`name regex "^[AB]":`, names(regex))

	// raw driver: rawColl.Find(ctx, bson.M{"age": bson.M{"$gte": 18}})
	// $-prefixed operator passed straight through to the server.
	passthrough, err := users.Where("age", "$gte", 18).All(ctx)
	must(err)
	fmt.Println(`$gte passthrough:`, names(passthrough))

	// ---------------------------------------------------------------------
	section("ID")
	// ---------------------------------------------------------------------
	// raw driver: rawColl.FindOne(ctx, bson.M{"name": "Ada"}).Decode(&ada)
	ada, err := users.Where("name", "=", "Ada").One(ctx)
	must(err)
	// raw driver: oid, err := bson.ObjectIDFromHex(ada.ID.Hex())
	//             rawColl.FindOne(ctx, bson.M{"_id": oid}).Decode(&byID)
	byID, err := users.Query().ID(ada.ID.Hex()).One(ctx)
	must(err)
	fmt.Println("ID(hex):", byID.Name)

	// ---------------------------------------------------------------------
	section("Raw and AnyOf")
	// ---------------------------------------------------------------------
	// raw driver: rawColl.Find(ctx, bson.M{"$nor": []any{bson.M{"status": "banned"}}})
	raw, err := users.Query().Raw(bson.M{"$nor": []any{bson.M{"status": "banned"}}}).All(ctx)
	must(err)
	fmt.Println("Raw $nor banned:", names(raw))

	// raw driver: rawColl.Find(ctx, bson.M{"$or": []any{
	//                 bson.M{"status": "trial"},
	//                 bson.M{"score": bson.M{"$gt": 90}},
	//             }})
	orRes, err := users.Query().AnyOf(
		bson.M{"status": "trial"},
		bson.M{"score": bson.M{"$gt": 90}},
	).All(ctx)
	must(err)
	fmt.Println("AnyOf(trial, score>90):", names(orRes))

	// ---------------------------------------------------------------------
	section("Select, Omit, Projection")
	// ---------------------------------------------------------------------
	// raw driver: opts := options.Find().SetProjection(bson.D{{Key: "name", Value: 1}, {Key: "age", Value: 1}})
	//             rawColl.Find(ctx, bson.M{"status": "active"}, opts)
	q := users.Query().Where("status", "=", "active").Select("name", "age")
	selected, err := q.All(ctx)
	must(err)
	fmt.Println("Select(name, age):", selected, "proj:", q.Projection())

	// raw driver: opts := options.Find().SetProjection(bson.D{{Key: "tags", Value: 0}, {Key: "email", Value: 0}})
	//             rawColl.Find(ctx, bson.M{"status": "active"}, opts)
	q2 := users.Query().Where("status", "=", "active").Omit("tags", "email")
	omitted, err := q2.All(ctx)
	must(err)
	fmt.Println("Omit(tags, email):", names(omitted), "proj:", q2.Projection())

	// ---------------------------------------------------------------------
	section("Sort, Skip, Limit, Page")
	// ---------------------------------------------------------------------
	// raw driver: opts := options.Find().SetSort(bson.D{{Key: "age", Value: -1}, {Key: "_id", Value: 1}})
	//             rawColl.Find(ctx, bson.M{}, opts)
	// (bson.D keeps key order; a bson.M sort would randomize which key is primary)
	q3 := users.Query().Sort("-age", "_id")
	oldest, err := q3.All(ctx)
	must(err)
	fmt.Println("Sort(-age, _id):", names(oldest), "sort:", q3.SortDoc())

	// raw driver: opts := options.Find().SetSort(bson.D{{Key: "age", Value: 1}}).SetSkip(1)
	//             rawColl.Find(ctx, bson.M{}, opts)
	skipped, err := users.Query().Sort("age").Skip(1).All(ctx)
	must(err)
	fmt.Println("Sort(age).Skip(1):", names(skipped))

	// raw driver: opts := options.Find().SetSort(bson.D{{Key: "age", Value: 1}}).SetLimit(2)
	//             rawColl.Find(ctx, bson.M{}, opts)
	limited, err := users.Query().Sort("age").Limit(2).All(ctx)
	must(err)
	fmt.Println("Sort(age).Limit(2):", names(limited))

	// raw driver: opts := options.Find().SetSort(bson.D{{Key: "age", Value: 1}}).SetSkip(2).SetLimit(2)
	//             rawColl.Find(ctx, bson.M{}, opts) // page 2 of 2-per-page = skip (2-1)*2, limit 2
	paged, err := users.Query().Sort("age").Page(2, 2).All(ctx)
	must(err)
	fmt.Println("Sort(age).Page(2, 2):", names(paged))

	// ---------------------------------------------------------------------
	section("One")
	// ---------------------------------------------------------------------
	// raw driver: opts := options.FindOne().SetSort(bson.D{{Key: "age", Value: 1}})
	//             rawColl.FindOne(ctx, bson.M{}, opts).Decode(&youngest)
	youngest, err := users.Query().Sort("age").One(ctx)
	must(err)
	fmt.Println("One (youngest):", youngest.Name)

	// ---------------------------------------------------------------------
	section("Count and Exists")
	// ---------------------------------------------------------------------
	// raw driver: rawColl.CountDocuments(ctx, bson.M{"status": "active"})
	n, err := users.Where("status", "=", "active").Count(ctx)
	must(err)
	fmt.Println("Count(status=active):", n)

	// raw driver: opts := options.FindOne().SetProjection(bson.D{{Key: "_id", Value: 1}})
	//             err := rawColl.FindOne(ctx, bson.M{"email": "ada@example.com"}, opts).Err()
	//             taken := err == nil // and check errors.Is(err, mongo.ErrNoDocuments) for the false case
	taken, err := users.Where("email", "=", "ada@example.com").Exists(ctx)
	must(err)
	fmt.Println("Exists(ada@example.com):", taken)

	missing, err := users.Where("email", "=", "nobody@example.com").Exists(ctx)
	must(err)
	fmt.Println("Exists(nobody@example.com):", missing)

	// ---------------------------------------------------------------------
	section("Update: Set, Inc, Mul, Min, Max, Rename, CurrentDate")
	// ---------------------------------------------------------------------
	// raw driver: rawColl.UpdateMany(ctx, bson.M{"name": "Bob"}, bson.M{
	//                 "$set":         bson.M{"status": "verified"},
	//                 "$inc":         bson.M{"score": 5},
	//                 "$mul":         bson.M{"age": 1},
	//                 "$min":         bson.M{"rank": 100},
	//                 "$max":         bson.M{"bonus": 0},
	//                 "$currentDate": bson.M{"verified_at": true},
	//             })
	upd, err := users.Where("name", "=", "Bob").Update(ctx,
		good.Set(bson.M{"status": "verified"}).
			Inc("score", 5).
			Mul("age", 1).
			Min("rank", 100).
			Max("bonus", 0).
			CurrentDate("verified_at"))
	must(err)
	fmt.Printf("Update(Bob): matched=%d modified=%d\n", upd.MatchedCount, upd.ModifiedCount)

	// raw driver: rawColl.UpdateMany(ctx, bson.M{"name": "Bob"},
	//                 bson.M{"$rename": bson.M{"verified_at": "verified_on"}})
	renamed, err := users.Where("name", "=", "Bob").Update(ctx,
		new(good.Update).Rename("verified_at", "verified_on"))
	must(err)
	fmt.Printf("Update(Bob).Rename: matched=%d modified=%d\n", renamed.MatchedCount, renamed.ModifiedCount)

	// ---------------------------------------------------------------------
	section("Update: array operators")
	// ---------------------------------------------------------------------
	// raw driver: rawColl.UpdateOne(ctx, bson.M{"name": "Bob"},
	//                 bson.M{"$push": bson.M{"tags": bson.M{"$each": []string{"verified", "beta"}}}})
	pushed, err := users.Where("name", "=", "Bob").UpdateOne(ctx,
		good.Push("tags", "verified", "beta"))
	must(err)
	fmt.Printf("UpdateOne(Bob).Push: matched=%d modified=%d\n", pushed.MatchedCount, pushed.ModifiedCount)

	// raw driver: rawColl.UpdateOne(ctx, bson.M{"name": "Bob"},
	//                 bson.M{"$addToSet": bson.M{"tags": bson.M{"$each": []string{"beta", "new"}}}})
	added, err := users.Where("name", "=", "Bob").UpdateOne(ctx,
		new(good.Update).AddToSet("tags", "beta", "new"))
	must(err)
	fmt.Printf("UpdateOne(Bob).AddToSet: matched=%d modified=%d\n", added.MatchedCount, added.ModifiedCount)

	// raw driver: rawColl.UpdateOne(ctx, bson.M{"name": "Bob"}, bson.M{"$pull": bson.M{"tags": "beta"}})
	pulled, err := users.Where("name", "=", "Bob").UpdateOne(ctx,
		new(good.Update).Pull("tags", "beta"))
	must(err)
	fmt.Printf("UpdateOne(Bob).Pull: matched=%d modified=%d\n", pulled.MatchedCount, pulled.ModifiedCount)

	// raw driver: rawColl.UpdateOne(ctx, bson.M{"name": "Bob"}, bson.M{"$pop": bson.M{"tags": 1}})
	// ($pop: 1 means last; -1 means first — a detail [Update.PopFirst]/[Update.PopLast] name for you)
	popped, err := users.Where("name", "=", "Bob").UpdateOne(ctx,
		new(good.Update).PopLast("tags"))
	must(err)
	fmt.Printf("UpdateOne(Bob).PopLast: matched=%d modified=%d\n", popped.MatchedCount, popped.ModifiedCount)

	// raw driver: rawColl.UpdateOne(ctx, bson.M{"name": "Bob"}, bson.M{"$unset": bson.M{"verified_on": ""}})
	unset, err := users.Where("name", "=", "Bob").UpdateOne(ctx,
		new(good.Update).Unset("verified_on"))
	must(err)
	fmt.Printf("UpdateOne(Bob).Unset: matched=%d modified=%d\n", unset.MatchedCount, unset.ModifiedCount)

	// raw driver: rawColl.UpdateOne(ctx, bson.M{"name": "Bob"},
	//                 bson.M{"$bit": bson.M{"score": bson.M{"or": 0}}})
	custom, err := users.Where("name", "=", "Bob").UpdateOne(ctx,
		new(good.Update).Op("$bit", bson.M{"score": bson.M{"or": 0}}))
	must(err)
	fmt.Printf("UpdateOne(Bob).Op($bit): matched=%d modified=%d\n", custom.MatchedCount, custom.ModifiedCount)

	// ---------------------------------------------------------------------
	section("Upsert")
	// ---------------------------------------------------------------------
	// raw driver: opts := options.UpdateOne().SetUpsert(true)
	//             rawColl.UpdateOne(ctx, bson.M{"name": "Zed"}, bson.M{
	//                 "$set":         bson.M{"status": "active"},
	//                 "$setOnInsert": bson.M{"age": 22, "email": "zed@example.com"},
	//             }, opts)
	upserted, err := users.Where("name", "=", "Zed").Upsert(ctx,
		good.Set(bson.M{"status": "active"}).SetOnInsert(bson.M{"age": 22, "email": "zed@example.com"}))
	must(err)
	fmt.Printf("Upsert(Zed): matched=%d upsertedID=%v\n", upserted.MatchedCount, upserted.UpsertedID)

	// ---------------------------------------------------------------------
	section("Replace")
	// ---------------------------------------------------------------------
	zed, err := users.Where("name", "=", "Zed").One(ctx)
	must(err)
	// raw driver: rawColl.ReplaceOne(ctx, bson.M{"name": "Zed"}, User{
	//                 ID: zed.ID, Name: "Zed", Age: 23, Email: "zed@example.com", Status: "active",
	//             })
	replaced, err := users.Where("name", "=", "Zed").Replace(ctx, User{
		ID: zed.ID, Name: "Zed", Age: 23, Email: "zed@example.com", Status: "active",
	})
	must(err)
	fmt.Printf("Replace(Zed): matched=%d modified=%d\n", replaced.MatchedCount, replaced.ModifiedCount)

	// ---------------------------------------------------------------------
	section("DeleteOne and Delete")
	// ---------------------------------------------------------------------
	// raw driver: rawColl.DeleteOne(ctx, bson.M{"name": "Zed"})
	delOne, err := users.Where("name", "=", "Zed").DeleteOne(ctx)
	must(err)
	fmt.Printf("DeleteOne(Zed): deleted=%d\n", delOne.DeletedCount)

	// raw driver: rawColl.DeleteMany(ctx, bson.M{"status": "banned"})
	delMany, err := users.Where("status", "=", "banned").Delete(ctx)
	must(err)
	fmt.Printf("Delete(status=banned): deleted=%d\n", delMany.DeletedCount)

	// ---------------------------------------------------------------------
	section("Decode: interop with the embedded driver collection")
	// ---------------------------------------------------------------------
	// raw driver, decoded by hand instead of good.Decode:
	//   cur, err := rawColl.Find(ctx, bson.M{})
	//   if err != nil { log.Fatal(err) }
	//   var rest []User
	//   defer cur.Close(ctx)
	//   err = cur.All(ctx, &rest)
	cur, err := users.Find(ctx, bson.M{})
	rest, err := good.Decode[User](ctx, cur, err)
	must(err)
	fmt.Println("Decode(raw Find):", names(rest))

	// ---------------------------------------------------------------------
	section("Err and Filter: a query that failed to build")
	// ---------------------------------------------------------------------
	// raw driver has no equivalent to catch this at build time: a typo'd operator
	// written by hand, bson.M{"age": bson.M{"@@": 1}}, reaches Find as a filter the
	// server rejects only once the query actually runs.
	bad := users.Where("age", "@@", 1)
	fmt.Println("bad query Err():", bad.Err())
	fmt.Println("filter so far:", bad.Filter())
}

func names(users []User) []string {
	out := make([]string, len(users))
	for i, u := range users {
		out[i] = u.Name
	}
	return out
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
