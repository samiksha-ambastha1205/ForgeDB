
.PHONY: test race vet bench check

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

bench:
	go test -run=^$$ -bench=. -benchmem ./...

check: vet race
