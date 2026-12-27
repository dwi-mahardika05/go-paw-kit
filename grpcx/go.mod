module github.com/dwi-mahardika05/go-paw-kit/grpcx

go 1.26.11

require (
	github.com/dwi-mahardika05/go-paw-kit v0.3.0
	google.golang.org/grpc v1.85.1
)

// For development inside this repository; ignored by projects that import this module.
replace github.com/dwi-mahardika05/go-paw-kit => ../
