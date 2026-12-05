package archtest

import (
	"os"
	"regexp"
	"testing"
)

// purposes says why Writ needs each module that go.mod requires directly.
// go.mod holds the versions.
var purposes = map[string]string{
	"github.com/aws/aws-sdk-go-v2":             "the AWS SDK's core types, under the modules below",
	"github.com/aws/aws-sdk-go-v2/config":      "the credential chain of the host's AWS identity",
	"github.com/aws/aws-sdk-go-v2/credentials": "static credentials for the S3 stand-in of the end-to-end tests",
	"github.com/aws/aws-sdk-go-v2/service/s3":  "the S3 client of the end-to-end tests, against a local stand-in",
	"github.com/aws/aws-sdk-go-v2/service/sts": "sts:AssumeRole in internal/awsrole",
	"github.com/aws/smithy-go":                 "the AWS SDK's error and middleware types",
	"github.com/coreos/go-oidc/v3":             "OIDC discovery, token verification, and userinfo",
	"github.com/go-jose/go-jose/v4":            "JWS and JWK parsing under go-oidc",
	"github.com/hashicorp/hcl/v2":              "parsing the server config, and reading and writing OpenTofu code",
	"github.com/jackc/pgx/v5":                  "the Postgres driver of database/sql",
	"github.com/mattn/go-isatty":               "whether the CLI writes to a terminal",
	"github.com/modelcontextprotocol/go-sdk":   "the stdio server of writ mcp",
	"github.com/open-policy-agent/opa":         "compiling and evaluating Rego policies",
	"github.com/zclconf/go-cty":                "the plugin protocol's msgpack values and schema types, and HCL values",
	"golang.org/x/net":                         "idna, to compare host names, and html, to read pages in the UI's tests",
	"golang.org/x/oauth2":                      "the OAuth device flow and the code flow with PKCE",
	"golang.org/x/sys":                         "system calls the standard library lacks, such as Fchmodat that follows no link",
	"golang.org/x/tools":                       "go/packages, for this package's tests",
	"google.golang.org/grpc":                   "the client of the plugin protocol; OPA requires it too",
	"google.golang.org/protobuf":               "the generated messages of the plugin protocol",
	"modernc.org/sqlite":                       "SQLite in pure Go, so writ serve --dev needs no cgo",
}

// TestEveryDependencyHasAPurpose fails a module that go.mod requires
// directly and purposes does not explain, and a purpose go.mod no longer
// needs, so adding a dependency means saying here why.
func TestEveryDependencyHasAPurpose(t *testing.T) {
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	direct := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\t(\S+) v\S+$`).FindAllSubmatch(mod, -1) {
		direct[string(m[1])] = true
	}
	if len(direct) == 0 {
		t.Fatal("go.mod lists no direct requirement")
	}
	for m := range direct {
		if purposes[m] == "" {
			t.Errorf("go.mod requires %s, and purposes in internal/archtest/deps_test.go does not say why Writ needs it", m)
		}
	}
	for m := range purposes {
		if !direct[m] {
			t.Errorf("purposes explains %s, which go.mod no longer requires directly", m)
		}
	}
}
