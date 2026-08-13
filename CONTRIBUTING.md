# Contributing

Read [GRAPH.md](GRAPH.md) first — architecture overview, one diagram per concern.

## Setup

```
go vet ./...
go test -race ./...
```

Integration tests skip themselves without `GOOD_TEST_URI`. To run them:

```
make mongo-up            # docker mongo:8 on :27017
make test-integration
make mongo-down
```

## Where things live

| Adding... | Goes in |
|---|---|
| New `Where` operator | `filter.go` (operator table in `cond`) |
| New query builder method (`Sort`, `Select`, ...) | `query.go` |
| New `Update` method (`Set`, `Push`, ...) | `update.go` |
| New sentinel error | `errors.go`, then wire it where the check belongs |

## Conventions

- **Builders mutate and return `*Query[T]` / `*Update`.** No new return types.
- **Errors are deferred, not returned.** Record via `fail(err)`, keep the chain flat, first error wins. Don't add `error` return values to builder methods.
- **`merge` never drops a condition.** If you touch filter merging, keep re-`Where`-ing the same field additive (see GRAPH.md §4).
- **Writes must stay guarded.** Any new write terminal goes through `checkWrite` — empty filter, skip/limit, sorted `DeleteOne` are refused, not silently allowed.
- **No magic.** No soft deletes, default scopes, implicit timestamps. If it's not obvious from the chain, don't add it.

## Tests

Every new operator/builder method needs a unit test in the matching `*_test.go`. If it touches a write terminal or filter shape, add a case to `integration_test.go` too.

## PRs

Small, focused. One rule/operator/method per PR is fine. Explain *why* in the description, not just *what* — the diff already shows what.
