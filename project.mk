PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

.PHONY: dates vet-lab

lint: vet-lab

vet-lab:
	go vet -tags lab ./lab

dates:
	scripts/dates
