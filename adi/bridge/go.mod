module github.com/a-h-i/autark8s/adi/bridge

go 1.27

replace github.com/a-h-i/autark8s/adi => ..

require (
	github.com/a-h-i/autark8s/adi v0.0.0
	github.com/miekg/dns v1.1.74
	google.golang.org/grpc v1.86.0
	google.golang.org/protobuf v1.36.12
	gopkg.in/yaml.v3 v3.0.1
)

require (
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260921155816-b14227669459 // indirect
)
