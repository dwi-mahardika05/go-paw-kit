module gitlab.com/pawbytes/go-paw-kit/cache/redis

go 1.26.11

require (
	github.com/redis/go-redis/v9 v9.24.1
	gitlab.com/pawbytes/go-paw-kit v0.2.0
)

// For development inside this repository; ignored by projects that import this module.
replace gitlab.com/pawbytes/go-paw-kit => ../..
