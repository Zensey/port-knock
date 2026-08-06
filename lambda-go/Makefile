.PHONY: build-GoHandler

build-GoHandler:
ifeq ($(OS),Windows_NT)
	set GOOS=linux&& set GOARCH=arm64&& set CGO_ENABLED=0&& go build -tags lambda.norpc -o "$(ARTIFACTS_DIR)/bootstrap" main.go auth.go iot.go
else
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -tags lambda.norpc -o "$(ARTIFACTS_DIR)/bootstrap" main.go auth.go iot.go
endif
