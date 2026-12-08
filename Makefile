SEED    ?= https://go.dev/doc/
INCLUDE ?= https://go.dev/
MAX     ?= 400

.PHONY: build test bench crawl index serve demo clean

build:
	go build -o bin/goseek ./cmd/goseek

test:
	go vet ./...
	go test -race ./...

bench:
	go test -run '^$$' -bench . -benchmem ./...

crawl: build
	./bin/goseek crawl -seed $(SEED) -include $(INCLUDE) -max $(MAX) -out data/pages.jsonl

index: build
	./bin/goseek index -in data/pages.jsonl -out data/index.gob

serve: build
	./bin/goseek serve -index data/index.gob

# Full pipeline: crawl -> index -> serve on http://localhost:8080
demo: crawl index serve

clean:
	rm -rf bin data/pages.jsonl
