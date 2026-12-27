module github.com/dwi-mahardika05/go-paw-kit/cache/redis

go 1.26.11

require (
	github.com/redis/go-redis/v9 v9.24.1
	github.com/dwi-mahardika05/go-paw-kit v0.3.0
)

// For development inside this repository; ignored by projects that import this module.
replace github.com/dwi-mahardika05/go-paw-kit => ../..
