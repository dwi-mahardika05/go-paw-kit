module github.com/dwi-mahardika05/go-paw-kit/cache/redis

go 1.26.11

require (
	github.com/dwi-mahardika05/go-paw-kit v0.3.0
	github.com/redis/go-redis/v9 v9.24.1
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	go.uber.org/atomic v1.12.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

// For development inside this repository; ignored by projects that import this module.
replace github.com/dwi-mahardika05/go-paw-kit => ../..
