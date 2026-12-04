package importer

import "testing"

// An attachment's label names what it joins by the names inside their
// ARNs, never the ARN or its account id.
func TestARNName(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"arn:aws:iam::aws:policy/AdministratorAccess", "AdministratorAccess"},
		{"arn:aws:iam::123456789012:policy/team/Deploy", "Deploy"},
		{"arn:aws:elasticloadbalancing:ap-south-1:123456789012:targetgroup/web/0123456789abcdef", "web"},
		{"arn:aws:iam::123456789012:role/app-apply", "app-apply"},
		{"arn:aws:sns:ap-south-1:123456789012:alerts", "alerts"},
		{"app-apply", "app-apply"},
		{"i-0123456789abcdef0", "i-0123456789abcdef0"},
		{"arn:aws:s3:::bucket", "bucket"},
		{"arn:aws:iam::123456789012:policy", "policy"},
	} {
		if got := arnName(tc.in); got != tc.want {
			t.Errorf("arnName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
