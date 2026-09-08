// terraform-provider-awssignin manages the AWS Sign-In console network gate.
//
// The AWS Sign-In console-authorization API (GA June 2026) has no resource in
// hashicorp/aws, and no CloudFormation type that awscc could surface, so the
// only declarative path today is a provider of our own. It wraps five
// operations from github.com/aws/aws-sdk-go-v2/service/signin.
//
// Why this API is worth a provider rather than a shell script: it is the one
// network control that works in an Organizations MANAGEMENT account (SCPs and
// RCPs are both exempt there), it gates the console with no VPN routing at all,
// and a wrong value locks every human out - which is exactly the class of change
// that belongs in a plan someone reads before it happens.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/kuberly/terraform-provider-awssignin/internal/provider"
)

// version is stamped at build time: -ldflags "-X main.version=1.0.0".
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run with support for debuggers like delve")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		// Must match the source address used in required_providers.
		Address: "registry.opentofu.org/kuberly/awssignin",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
