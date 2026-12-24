.PHONY: build install test clean dev-garage

BINARY_NAME=garage-manager
INSTALL_PATH=/usr/local/bin

build:
	go build -o $(BINARY_NAME) .

install: build
	sudo install -m 0755 $(BINARY_NAME) $(INSTALL_PATH)/

test:
	go vet ./...
	go test ./...

clean:
	rm -f $(BINARY_NAME)

# Local single-node Garage on 127.0.0.1:3900-3903 (needs a garage binary in PATH or GARAGE_BIN).
dev-garage:
	scripts/dev-garage.sh
