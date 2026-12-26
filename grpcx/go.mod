module gitlab.com/pawbytes/go-paw-kit/grpcx

go 1.26.11

require (
	gitlab.com/pawbytes/go-paw-kit v0.2.0
	google.golang.org/grpc v1.85.1
)

// For development inside this repository; ignored by projects that import this module.
replace gitlab.com/pawbytes/go-paw-kit => ../
