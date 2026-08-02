GOOD_TEST_URI ?= mongodb://localhost:27017
MONGO_IMAGE   ?= mongo:8
MONGO_NAME    ?= good-mongo

.PHONY: all
all: vet test

.PHONY: vet
vet:
	go vet ./...

# Unit tests only: integration tests skip themselves without GOOD_TEST_URI.
.PHONY: test
test:
	go test -race ./...

.PHONY: cover
cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

# Integration tests against a real server. Start one with `make mongo-up`.
.PHONY: test-integration
test-integration:
	GOOD_TEST_URI=$(GOOD_TEST_URI) go test -race ./...

.PHONY: mongo-up
mongo-up:
	docker run -d --rm --name $(MONGO_NAME) -p 27017:27017 $(MONGO_IMAGE)

.PHONY: mongo-down
mongo-down:
	docker stop $(MONGO_NAME)

.PHONY: tidy
tidy:
	go mod tidy
	git diff --exit-code go.mod go.sum
