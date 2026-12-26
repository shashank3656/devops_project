.PHONY: deps build test assistant-eval test-clean

deps:
	go mod download
	go mod tidy

build:
	go build -o backend .

# Go tests must compile in the same directory as package main. Sources live in test/;
# this target stages them into the backend root for the test run only.
TEST_SOURCES := $(wildcard test/*_test.go)

test: $(TEST_SOURCES)
	@cp test/*_test.go .
	@set -e; trap '$(MAKE) test-clean' EXIT; go test . -count=1

# How often the assistant is right, on made-up records. See docs/AI_ASSISTANT.md.
assistant-eval: $(TEST_SOURCES)
	@cp test/*_test.go .
	@set -e; trap '$(MAKE) test-clean' EXIT; go test . -count=1 -run 'TestAssistant(Brief)?Evaluation' -v

# Compares the security checks with the planted problems of the practice app. See practice/README.md.
practice-check: $(TEST_SOURCES)
	@cp test/*_test.go .
	@set -e; trap '$(MAKE) test-clean' EXIT; go test . -count=1 -run 'TestPractice' -v

.PHONY: practice-check

test-clean:
	@rm -f $(notdir $(TEST_SOURCES))
