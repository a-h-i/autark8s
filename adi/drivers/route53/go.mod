module github.com/a-h-i/autark8s/adi/drivers/route53

go 1.27

require (
	github.com/a-h-i/autark8s/adi v0.0.0
	github.com/aws/aws-sdk-go-v2 v1.49.1
	github.com/aws/aws-sdk-go-v2/credentials v1.21.11
	github.com/aws/aws-sdk-go-v2/service/iam v1.71.0
	github.com/aws/aws-sdk-go-v2/service/route53 v1.74.0
	github.com/aws/aws-sdk-go-v2/service/sts v1.56.1
	github.com/aws/smithy-go v1.30.0
	golang.org/x/sync v0.25.0
	google.golang.org/grpc v1.86.0
	google.golang.org/protobuf v1.36.12
)

require (
	github.com/aws/aws-sdk-go-v2/internal/configsources v1.5.16 // indirect
	github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 v2.8.16 // indirect
	github.com/aws/aws-sdk-go-v2/internal/v4a v1.5.16 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding v1.13.28 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/presigned-url v1.14.16 // indirect
	golang.org/x/net v0.60.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/text v0.42.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260921155816-b14227669459 // indirect
)

replace github.com/a-h-i/autark8s/adi => ../..
